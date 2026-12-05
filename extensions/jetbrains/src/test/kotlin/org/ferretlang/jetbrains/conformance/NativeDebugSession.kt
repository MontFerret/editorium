package org.ferretlang.jetbrains.conformance

import com.google.gson.JsonObject
import com.intellij.execution.process.ProcessListener
import com.intellij.execution.process.ProcessEvent
import com.intellij.execution.process.ProcessOutputTypes
import com.intellij.execution.ui.RunContentDescriptor
import com.intellij.openapi.command.WriteCommandAction
import com.intellij.openapi.fileEditor.FileDocumentManager
import com.intellij.openapi.fileEditor.FileEditorManager
import com.intellij.openapi.project.Project
import com.intellij.openapi.util.Key
import com.intellij.openapi.vfs.VirtualFile
import com.intellij.testFramework.PlatformTestUtil
import com.intellij.xdebugger.XDebugSessionListener
import com.intellij.xdebugger.XDebuggerManager
import com.intellij.xdebugger.XDebuggerUtil
import com.intellij.xdebugger.XSourcePosition
import com.intellij.xdebugger.breakpoints.XBreakpointProperties
import com.intellij.xdebugger.breakpoints.XLineBreakpoint
import com.intellij.xdebugger.frame.XExecutionStack
import com.intellij.xdebugger.frame.XStackFrame
import com.intellij.xdebugger.impl.XDebugSessionImpl
import com.intellij.xdebugger.impl.XDebuggerUtilImpl
import org.ferretlang.jetbrains.debugger.FerretBreakpointType
import org.ferretlang.jetbrains.debugger.FerretStackFrame
import org.ferretlang.jetbrains.debugger.FerretSuspendContext
import org.ferretlang.jetbrains.run.FerretRunConfiguration
import java.nio.file.Path
import java.util.concurrent.atomic.AtomicReference

internal class NativeDebugSession(
    private val project: Project,
    private val configuration: FerretRunConfiguration,
    private val observedProcess: AtomicReference<ObservedDebugProcess>,
    private val start: (FerretRunConfiguration) -> RunContentDescriptor,
    private val dispose: (RunContentDescriptor) -> Unit,
) {
    private val manager get() = XDebuggerManager.getInstance(project)
    private val breakpoints = mutableListOf<XLineBreakpoint<XBreakpointProperties<*>>>()
    private var descriptor: RunContentDescriptor? = null
    private var session: XDebugSessionImpl? = null
    private var inspection: NativeDebugInspection? = null
    private var adapter: ObservedDebugProcess? = null
    private var stopping = false
    private var previousGeneration = 0L
    private var frames = emptyList<FerretStackFrame>()

    fun dispatch(method: String, args: JsonObject, source: VirtualFile?, emit: (String, String, Any) -> Unit): Any {
        when (method) {
            "debug.breakpoints" -> return setBreakpoints(requireNotNull(source), args)
            "debug.launch" -> return launch(args, emit)
            "debug.capabilities" -> return mapOf("distantRange" to false)
        }
        val active = requireNotNull(session)
        val frame = checkedFrame(args, active)
        val inspect = requireNotNull(inspection)
        return when (method) {
            "debug.bindings" -> bindings(active)
            "debug.frames" -> frames(active).map(::frameObservation)
            "debug.selectFrame" -> selectFrame(active, requireNotNull(args.string("target")))
            "debug.scope" -> inspect.scope(frame, requireNotNull(args.string("scope")))
            "debug.evaluate" -> inspect.evaluate(frame, requireNotNull(args.string("expression")))
            "debug.expand" -> inspect.expand(frame, requireNotNull(args.string("node")), args.string("continuation").orEmpty(),
                args.string("view").orEmpty(), args.number("offset") ?: 0)
            "debug.control" -> control(active, requireNotNull(args.string("action")), args.get("expectStop").asBoolean, emit)
            "debug.watch.add" -> inspect.addWatch(requireNotNull(args.string("expression")))
            "debug.watch.read" -> inspect.readWatch(frame, requireNotNull(args.string("watch")))
            "debug.watch.remove" -> inspect.removeWatch(requireNotNull(args.string("watch")))
            "debug.inspection.start" -> inspect.hold(frame, requireNotNull(args.string("node")))
            "debug.inspection.release" -> inspect.release(requireNotNull(args.string("id")))
            else -> error("Unknown debugger operation $method")
        }
    }

    private fun setBreakpoints(source: VirtualFile, args: JsonObject): Map<String, Any> {
        val type = XDebuggerUtil.getInstance().findBreakpointType(FerretBreakpointType::class.java)
        WriteCommandAction.runWriteCommandAction(project) {
            breakpoints.forEach(manager.breakpointManager::removeBreakpoint)
            breakpoints.clear()
            for (line in args.getAsJsonArray("lines")) {
                breakpoints.add(manager.breakpointManager.addLineBreakpoint(type, source.url, line.asInt, null))
            }
        }
        if (args.get("live")?.asBoolean == true) {
            val active = requireNotNull(session)
            await("verified live replacement") {
                breakpoints.all { active.getBreakpointPresentation(it)?.icon == XDebuggerUtilImpl.getVerifiedIcon(it) }
            }
        }
        return emptyMap()
    }

    private fun launch(args: JsonObject, emit: (String, String, Any) -> Unit): Map<String, Any?> {
        closeLaunch()
        configuration.parametersJson = args.get("parameters")?.takeUnless { it.isJsonNull }?.toString() ?: "{}"
        observedProcess.set(null)
        val content = start(configuration).also { descriptor = it }
        val handler = requireNotNull(content.processHandler)
        await("native session and first selected frame") {
            manager.debugSessions.any { it.debugProcess.processHandler === handler && it.isSuspended && it.currentStackFrame != null }
        }
        val active = manager.debugSessions.single { it.debugProcess.processHandler === handler } as XDebugSessionImpl
        session = active
        val id = active.id.toString()
        val process = requireNotNull(observedProcess.get()) { "Missing real adapter child" }
        check(process.isAlive)
        adapter = process
        inspection = NativeDebugInspection(active, process) { name, data -> emit(name, id, data) }
        stopping = false
        previousGeneration = 0
        frames = emptyList()
        val diagnostic = StringBuffer()
        val terminal = object : ProcessListener {
            private var emitted = false
            @Synchronized
            fun observeTermination() {
                if (emitted || !active.isStopped || !handler.isProcessTerminated) return
                emitted = true
                val code = handler.exitCode
                emit("terminated", id, mapOf("exitCode" to code, "diagnostic" to diagnostic.toString(),
                    "stopRequested" to stopping, "shutdownRequested" to process.requests().any { it.string("command") in setOf("terminate", "disconnect") }))
            }
            override fun onTextAvailable(event: ProcessEvent, outputType: Key<*>) {
                if (outputType == ProcessOutputTypes.STDERR && diagnostic.length < 8192) diagnostic.append(event.text)
            }
            override fun processTerminated(event: ProcessEvent) = observeTermination()
        }
        handler.addProcessListener(terminal)
        active.addSessionListener(object : XDebugSessionListener {
            override fun sessionStopped() = terminal.observeTermination()
        }, content)
        val child = process.toHandle()
        child.onExit().thenAccept { emit("adapterExit", id, mapOf("pid" to it.pid(), "code" to process.exitValue(), "forced" to process.forced)) }
        emitStop(active, emit)
        val runtime = process.responses("launch").lastOrNull()?.getAsJsonObject("body")?.string("runtimeName")
        return mapOf("session" to id, "pid" to child.pid(), "runtime" to runtime)
    }

    private fun control(active: XDebugSessionImpl, action: String, expectStop: Boolean, emit: (String, String, Any) -> Unit): Map<String, Any> {
        inspection?.invalidate()
        frames = emptyList()
        when (action) {
            "over" -> active.stepOver(false)
            "into" -> active.stepInto()
            "out" -> active.stepOut()
            "continue" -> active.resume()
            "stop" -> { stopping = true; active.stop() }
            else -> error("Unknown native debugger action $action")
        }
        if (expectStop) {
            await("replacement native stop") {
                active.isSuspended && !active.isStopped &&
                    (active.currentStackFrame as? FerretStackFrame)?.stop?.generation?.let { it > previousGeneration } == true
            }
            emitStop(active, emit)
        }
        return emptyMap()
    }

    private fun emitStop(active: XDebugSessionImpl, emit: (String, String, Any) -> Unit) {
        val frame = active.currentStackFrame as FerretStackFrame
        previousGeneration = frame.stop.generation
        emit("stopped", active.id.toString(), mapOf("frame" to frame.frameId.toString(), "generation" to frame.stop.generation,
            "reason" to frame.stop.reason, "position" to position(active.currentPosition)))
    }

    private fun bindings(active: XDebugSessionImpl): List<Map<String, Any?>> {
        val tap = requireNotNull(adapter)
        val reply = requireNotNull(tap.responses("setBreakpoints").lastOrNull())
        val results = reply.getAsJsonObject("body").objects("breakpoints")
        return breakpoints.mapIndexed { index, point ->
            val result = results[index]
            val path = canonical(requireNotNull(session?.currentPosition?.file?.path))
            val resolved = result.number("line")?.let { line ->
                mapOf("path" to canonical(result.getAsJsonObject("source")?.string("path") ?: path),
                    "line" to line - 1, "column" to result.number("column")?.minus(1))
            }
            mapOf("requested" to mapOf("path" to path, "line" to point.line),
                "verified" to (active.getBreakpointPresentation(point)?.icon == XDebuggerUtilImpl.getVerifiedIcon(point)),
                "resolved" to resolved)
        }
    }

    private fun checkedFrame(args: JsonObject, active: XDebugSessionImpl): FerretStackFrame {
        val frame = active.currentStackFrame as? FerretStackFrame
        check(active.isSuspended && !active.isStopped && frame != null && active.id.toString() == args.string("session") &&
            frame.frameId.toString() == args.string("frame") && frame.stop.generation == args.get("generation").asLong) {
            "Expired native session, stop or frame"
        }
        return frame
    }

    private fun frames(active: XDebugSessionImpl): List<FerretStackFrame> {
        if (frames.isNotEmpty()) return frames
        val stack = (active.suspendContext as FerretSuspendContext).stack
        val collected = mutableListOf<FerretStackFrame>()
        var complete = false
        var failure: String? = null
        stack.computeStackFrames(0, object : XExecutionStack.XStackFrameContainer {
            override fun isObsolete(): Boolean = !active.isSuspended || active.isStopped
            override fun addStackFrames(stackFrames: List<XStackFrame>, last: Boolean) {
                check(collected.size + stackFrames.size <= 128) { "Native call stack exceeded observation bound" }
                collected.addAll(stackFrames.map { it as FerretStackFrame })
                complete = last
            }
            override fun errorOccurred(errorMessage: String) { failure = errorMessage }
        })
        await("native stack frame list") { complete || failure != null }
        check(failure == null) { failure.orEmpty() }
        frames = collected
        return frames
    }

    private fun selectFrame(active: XDebugSessionImpl, target: String): Map<String, Any?> {
        val stack = (active.suspendContext as FerretSuspendContext).stack
        val frame = frames(active).single { it.frameId.toString() == target }
        active.setCurrentStackFrame(stack, frame, frame == frames.first())
        val destination = requireNotNull(frame.sourcePosition)
        val editors = FileEditorManager.getInstance(project)
        await("native frame selection and source navigation") {
            active.currentStackFrame?.equalityObject == frame.equalityObject &&
                editors.selectedTextEditor?.let { editor ->
                    FileDocumentManager.getInstance().getFile(editor.document) == destination.file &&
                        editor.caretModel.logicalPosition.line == destination.line
                } == true
        }
        val editor = requireNotNull(editors.selectedTextEditor)
        val file = requireNotNull(FileDocumentManager.getInstance().getFile(editor.document))
        val offset = editor.caretModel.offset
        val line = editor.document.getLineNumber(offset)
        return mapOf("frame" to (active.currentStackFrame as FerretStackFrame).frameId.toString(), "position" to
            mapOf("path" to canonical(file.path), "line" to line, "column" to offset - editor.document.getLineStartOffset(line)))
    }

    private fun frameObservation(frame: FerretStackFrame) = mapOf("handle" to frame.frameId.toString(), "name" to frame.name,
        "position" to position(frame.sourcePosition))

    private fun position(position: XSourcePosition?): Map<String, Any?>? = position?.let {
        val file = FileDocumentManager.getInstance().getDocument(it.file)
        val column = file?.let { doc ->
            val first = doc.getLineStartOffset(it.line)
            val last = doc.getLineEndOffset(it.line)
            it.offset.takeIf { offset -> offset in first..last }?.minus(first)
        }
        mapOf("path" to canonical(it.file.path), "line" to it.line, "column" to column)
    }

    private fun canonical(path: String) = Path.of(path).toRealPath().toString()

    private fun await(label: String, ready: () -> Boolean) =
        PlatformTestUtil.waitWithEventsDispatching("Waiting for $label", ready, 15)

    private fun closeLaunch() {
        inspection?.close()
        descriptor?.let { content ->
            val handler = content.processHandler
            if (handler != null && !handler.isProcessTerminated) handler.destroyProcess()
            await("native Debug cleanup") { handler == null || handler.isProcessTerminated }
            dispose(content)
        }
        descriptor = null
        session = null
        inspection = null
        adapter = null
    }

    fun close() {
        try { closeLaunch() } finally {
            WriteCommandAction.runWriteCommandAction(project) {
                breakpoints.forEach(manager.breakpointManager::removeBreakpoint)
                breakpoints.clear()
            }
        }
    }

    companion object {
        val operations = listOf(
            "debug.breakpoints", "debug.launch", "debug.bindings", "debug.scope", "debug.frames", "debug.selectFrame",
            "debug.evaluate", "debug.expand", "debug.control", "debug.capabilities", "debug.watch.add", "debug.watch.read",
            "debug.watch.remove", "debug.inspection.start", "debug.inspection.release",
        )
    }
}
