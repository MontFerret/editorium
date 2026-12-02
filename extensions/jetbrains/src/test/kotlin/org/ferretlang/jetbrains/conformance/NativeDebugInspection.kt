package org.ferretlang.jetbrains.conformance

import com.google.gson.JsonObject
import com.intellij.testFramework.PlatformTestUtil
import com.intellij.xdebugger.frame.XValue
import com.intellij.xdebugger.frame.XValueContainer
import com.intellij.xdebugger.frame.XValueGroup
import com.intellij.xdebugger.frame.XValuePlace
import com.intellij.xdebugger.impl.XDebugSessionImpl
import com.intellij.xdebugger.impl.breakpoints.XExpressionImpl
import com.intellij.xdebugger.impl.frame.XWatchesViewImpl
import com.intellij.xdebugger.impl.ui.tree.nodes.WatchNodeImpl
import com.intellij.xdebugger.impl.ui.tree.nodes.WatchesRootNode
import com.intellij.xdebugger.impl.ui.tree.nodes.XValueContainerNode
import com.intellij.xdebugger.impl.ui.tree.nodes.XValueNodeImpl
import kotlinx.coroutines.runBlocking
import org.ferretlang.jetbrains.debugger.DapTestEvaluationCallback
import org.ferretlang.jetbrains.debugger.DapTestValueNode
import org.ferretlang.jetbrains.debugger.FerretStackFrame
import java.util.concurrent.CompletableFuture
import javax.swing.event.TreeModelEvent
import javax.swing.event.TreeModelListener

internal class NativeDebugInspection(
    private val session: XDebugSessionImpl,
    private val adapter: ObservedDebugProcess,
    private val emit: (String, Any) -> Unit,
) {
    private val nodes = mutableMapOf<String, Node>()
    private var serial = 0
    private var watch: Pair<String, String>? = null
    private var held: Held? = null

    private data class Node(val name: String, val value: XValue, val metadata: JsonObject?, val frame: FerretStackFrame) {
        var expansion: NativeInspectionNode? = null
        var displayNode: XValueNodeImpl? = null
    }

    private data class Held(val name: String, val identity: Map<String, Any>, val response: CompletableFuture<JsonObject>)

    fun invalidate() { nodes.clear() }

    fun scope(frame: FerretStackFrame, name: String): List<Map<String, Any?>> {
        val scopes = read(frame, frame)
        val group = requireNotNull(scopes.rows?.topGroups?.singleOrNull { it.name == name }) { "Missing native scope $name" }
        val scoped = requireNotNull(adapter.responses("scopes").lastOrNull { reply ->
            adapter.requestFor(reply)?.getAsJsonObject("arguments")?.number("frameId") == frame.frameId
        })
        val ref = scoped.getAsJsonObject("body").objects("scopes").single { it.string("name") == name }.number("variablesReference")
        val page = read(group, frame)
        return observations(page, frame, metadata(ref))
    }

    fun expand(frame: FerretStackFrame, handle: String, continuation: String, view: String, offset: Int): Map<String, Any?> {
        val root = node(frame, handle)
        var current = if (continuation.isEmpty()) root else node(frame, continuation)
        current.displayNode?.let { native ->
            native.tree.expandPath(native.path)
            await("native watch children") {
                native.loadedChildren.filterIsInstance<XValueNodeImpl>().let { rows ->
                    rows.isNotEmpty() && rows.all { it.rawValue != null }
                }
            }
            val metadata = metadata(current.metadata?.number("variablesReference"))
            val rendered = native.loadedChildren.filterIsInstance<XValueNodeImpl>().mapIndexed { index, row ->
                val name = requireNotNull(row.name)
                observe(name, row.valueContainer, frame, metadata.getOrNull(index)?.takeIf { it.string("name") == name }, row)
            }
            return mapOf("rows" to rendered)
        }
        if (continuation.isEmpty() && (root.metadata?.number("namedVariables") ?: 0) > 0 &&
            (root.metadata?.number("indexedVariables") ?: 0) > 0) {
            val name = if (view == "named") "Named" else "Indexed"
            val groups = root.expansion ?: read(root.value, frame).also { root.expansion = it }
            if (groups.rows?.let { rows -> (0 until rows.size()).any { rows.getName(it) == name } } != true) {
                advance(groups)
            }
            val group = observations(groups, frame, metadata(root.metadata?.number("variablesReference"), view))
                .singleOrNull { it["name"] == name }
            current = node(frame, requireNotNull(group?.get("handle") as? String) { "Missing native $name view" })
        }
        val ref = current.metadata?.number("variablesReference")
        val before = adapter.requests().size
        val page = current.expansion?.also { if (continuation.isNotEmpty() && offset > 0) advance(it) }
            ?: read(current.value, frame).also { current.expansion = it }
        val request = adapter.requests().drop(before).filter { it.string("command") == "variables" }.map {
            val arguments = it.getAsJsonObject("arguments")
            mapOf("filter" to arguments.string("filter"), "start" to arguments.number("start"), "count" to arguments.number("count"))
        }
        if (page.failure != null) return mapOf("error" to page.failure, "rows" to emptyList<Any>(), "requests" to request)
        val data = observations(page, frame, metadata(ref))
        val next = data.firstOrNull { it["kind"] == "continuation" }?.get("handle")
            ?: if (page.next != null) findHandle(current) else null
        val parent = current.metadata
        val selectedView = parent?.let { mapOf("name" to view, "count" to it.number(view + "Variables")) }
        return mapOf("rows" to data, "next" to next, "requests" to request, "view" to selectedView)
    }

    fun evaluate(frame: FerretStackFrame, expression: String): Map<String, Any> {
        val callback = DapTestEvaluationCallback()
        requireNotNull(session.currentStackFrame?.evaluator).evaluate(expression, callback, session.currentPosition)
        await("native expression evaluation") { callback.result.isCompleted }
        val result = runBlocking { callback.result.await() }
        return result.fold(
            { mapOf("value" to observe(expression, it, frame, null)) },
            { mapOf("error" to (it.message ?: "Native evaluation failed")) },
        )
    }

    fun addWatch(expression: String): Map<String, String> {
        check(watch == null)
        watchView().addWatchExpression(XExpressionImpl.fromText(expression), -1, false)
        await("registered native watch") { watchNodes().any { it.name == expression } }
        val id = "watch-${++serial}"
        watch = id to expression
        return mapOf("watch" to id)
    }

    fun readWatch(frame: FerretStackFrame, id: String): Map<String, Any> {
        val expression = watchExpression(id)
        await("refreshed native watch presentation") {
            watchNodes().singleOrNull { it.name == expression }?.let { !it.isObsolete && it.rawValue != null } == true
        }
        val native = watchNodes().single { it.name == expression }
        val metadata = adapter.responses("evaluate").lastOrNull { reply ->
            val args = adapter.requestFor(reply)?.getAsJsonObject("arguments")
            args?.string("expression") == expression && args.number("frameId") == frame.frameId
        }?.getAsJsonObject("body")
        val handle = newNode(Node(expression, native.valueContainer, metadata, frame).also { it.displayNode = native })
        return mapOf("watch" to id, "value" to mapOf(
            "handle" to handle, "kind" to "value", "name" to native.name, "display" to native.rawValue,
            "type" to native.valuePresentation?.type, "expandable" to !native.isLeaf, "native" to true,
            "named" to metadata?.number("namedVariables"), "indexed" to metadata?.number("indexedVariables"),
        ))
    }

    fun removeWatch(id: String): Map<String, Boolean> {
        val expression = watchExpression(id)
        val watchNode = watchNodes().single { it.name == expression }
        watchView().removeWatches(listOf(watchNode))
        await("removed native watch") { watchNodes().none { it.name == expression } }
        watch = null
        return mapOf("absent" to true)
    }

    fun hold(frame: FerretStackFrame, handle: String): Map<String, Any> {
        check(held == null)
        val row = node(frame, handle)
        val native = variableNode(row.name)
        val identity = mapOf("id" to "inspection-${++serial}", "frame" to frame.frameId.toString(),
            "generation" to frame.stop.generation, "node" to handle)
        val response = adapter.arm(requireNotNull(row.metadata?.number("variablesReference")))
        held = Held(row.name, identity, response)
        response.thenAccept { emit("inspectionHeld", inspectionEvent(identity, it)) }
        native.tree.expandPath(native.path)
        return identity
    }

    fun release(id: String): Map<String, Any> {
        val operation = requireNotNull(held)
        check(operation.identity["id"] == id)
        val reply = requireNotNull(operation.response.getNow(null)) { "Inspection response is still in flight" }
        val tree = requireNotNull(nativeTab().variablesView).tree
        val model = tree.model
        val snapshots = mutableListOf<Map<String, Any>>()
        fun snapshot(): Map<String, Any> {
            val row = findVariable(operation.name) ?: return emptyMap()
            val children = row.loadedChildren.orEmpty().filterIsInstance<XValueNodeImpl>().mapNotNull { child ->
                child.rawValue?.let { mapOf("name" to requireNotNull(child.name), "display" to it, "kind" to "value") }
            }
            return mapOf("parent" to row.rawValue.orEmpty(), "rows" to children)
        }
        fun sample() {
            val rows = snapshot()
            if (rows.isNotEmpty() && rows != snapshots.lastOrNull()) {
                check(snapshots.size < 64) { "Native Variables observation overflow" }
                snapshots.add(rows)
            }
        }
        val listener = object : TreeModelListener {
            override fun treeNodesChanged(e: TreeModelEvent) = sample()
            override fun treeNodesInserted(e: TreeModelEvent) = sample()
            override fun treeNodesRemoved(e: TreeModelEvent) = sample()
            override fun treeStructureChanged(e: TreeModelEvent) = sample()
        }
        // XDebugger can restore the replacement stop with this branch collapsed.
        // Establish its current tree while the obsolete response is still withheld.
        val current = variableNode(operation.name)
        tree.expandPath(current.path)
        await("current Variables before obsolete delivery") { (snapshot()["rows"] as? List<*>)?.isNotEmpty() == true }
        model.addTreeModelListener(listener)
        try {
            sample()
            val delivered = adapter.release()
            await("LSP4J delivery of obsolete Variables reply") { delivered.isDone }
            emit("inspectionReleased", inspectionEvent(operation.identity, reply))
            held = null
            await("replacement native Variables presentation") { (snapshot()["rows"] as? List<*>)?.isNotEmpty() == true }
            PlatformTestUtil.dispatchAllEventsInIdeEventQueue()
            return mapOf("snapshots" to snapshots + listOf(snapshot()))
        } finally {
            model.removeTreeModelListener(listener)
        }
    }

    private fun findVariable(name: String): XValueNodeImpl? {
        val root = nativeTab().variablesView?.tree?.root as? XValueContainerNode<*> ?: return null
        val locals = root.loadedChildren.orEmpty().firstOrNull { (it.valueContainer as? XValueGroup)?.name == "Locals" }
        return locals?.loadedChildren.orEmpty().filterIsInstance<XValueNodeImpl>().singleOrNull { it.name == name && !it.isObsolete }
    }

    private fun variableNode(name: String): XValueNodeImpl {
        val tree = requireNotNull(nativeTab().variablesView).tree
        await("native Locals tree row $name") {
            val root = tree.root as? XValueContainerNode<*>
            root?.loadedChildren.orEmpty().firstOrNull { (it.valueContainer as? XValueGroup)?.name == "Locals" }
                ?.let { tree.expandPath(it.path) }
            findVariable(name)?.rawValue != null
        }
        return requireNotNull(findVariable(name))
    }

    private fun inspectionEvent(identity: Map<String, Any>, reply: JsonObject): Map<String, Any?> {
        val rows = reply.getAsJsonObject("body").objects("variables")
        return identity + mapOf("sequence" to requireNotNull(reply.number("request_seq")), "rows" to rows.size,
            "firstName" to rows.firstOrNull()?.string("name"), "firstDisplay" to rows.firstOrNull()?.string("value"))
    }

    private fun nativeTab(): com.intellij.xdebugger.impl.ui.XDebugSessionTab {
        await("native Debug session tab") { session.sessionTabIfInitialized != null }
        return requireNotNull(session.sessionTabIfInitialized)
    }

    private fun watchView(): XWatchesViewImpl = requireNotNull(nativeTab().watchesView as? XWatchesViewImpl) {
        "The native Debug tab did not expose its Watch model"
    }

    private fun watchNodes(): List<WatchNodeImpl> =
        (watchView().tree.root as? WatchesRootNode)?.watchChildren.orEmpty().filterIsInstance<WatchNodeImpl>()

    private fun watchExpression(id: String) = requireNotNull(watch?.takeIf { it.first == id }).second

    private fun read(container: XValueContainer, frame: FerretStackFrame): NativeInspectionNode {
        val node = NativeInspectionNode { session.isSuspended && session.currentStackFrame?.equalityObject == frame.equalityObject }
        container.computeChildren(node)
        ready(node)
        return node
    }

    private fun advance(node: NativeInspectionNode) { node.more(); ready(node) }

    private fun ready(node: NativeInspectionNode) = await("XDebugger child page or error") {
        node.failure != null || (node.rows != null && (node.last || node.next != null))
    }

    private fun metadata(ref: Int?, filter: String? = null): List<JsonObject> {
        if (ref == null) return emptyList()
        return adapter.responses("variables").lastOrNull { reply ->
            val args = adapter.requestFor(reply)?.getAsJsonObject("arguments")
            ref == args?.number("variablesReference") && (filter == null || args.string("filter") == filter)
        }?.getAsJsonObject("body")?.objects("variables").orEmpty()
    }

    private fun observations(page: NativeInspectionNode, frame: FerretStackFrame, metadata: List<JsonObject>): List<Map<String, Any?>> {
        check(page.failure == null) { page.failure.orEmpty() }
        val rows = requireNotNull(page.rows)
        return (0 until rows.size()).map { index ->
            val name = rows.getName(index)
            observe(name, rows.getValue(index), frame, metadata.getOrNull(index)?.takeIf { it.string("name") == name })
        }
    }

    private fun observe(name: String, value: XValue, frame: FerretStackFrame, data: JsonObject?, native: XValueNodeImpl? = null): Map<String, Any?> {
        val model = DapTestValueNode()
        value.computePresentation(model, XValuePlace.TREE)
        await("XDebugger value presentation") { model.presentation.isCompleted }
        val presentation = runBlocking { model.presentation.await() }
        val kind = if (data?.getAsJsonObject("presentationHint")?.string("kind") != "virtual") "value"
            else if (name.endsWith("…]")) "continuation" else if (name.startsWith("[")) "range" else "group"
        return mapOf("handle" to newNode(Node(name, value, data, frame).also { it.displayNode = native }), "name" to name,
            "display" to (native?.rawValue ?: presentation.value),
            "type" to presentation.type, "kind" to kind, "expandable" to presentation.expandable, "native" to true,
            "named" to data?.number("namedVariables"), "indexed" to data?.number("indexedVariables"))
    }

    private fun newNode(node: Node): String {
        check(nodes.size < 4096) { "Debugger value history overflow" }
        return "node-${++serial}".also { nodes[it] = node }
    }

    private fun findHandle(node: Node): String = nodes.entries.single { it.value === node }.key

    private fun node(frame: FerretStackFrame, handle: String): Node = requireNotNull(
        nodes[handle]?.takeIf { it.frame.equalityObject == frame.equalityObject },
    ) { "Expired debugger node $handle" }

    private fun await(label: String, ready: () -> Boolean) =
        PlatformTestUtil.waitWithEventsDispatching("Waiting for $label", ready, 12)

    fun close() { adapter.release(); held = null }
}
