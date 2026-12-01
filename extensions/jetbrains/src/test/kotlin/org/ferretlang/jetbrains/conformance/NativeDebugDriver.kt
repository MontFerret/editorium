package org.ferretlang.jetbrains.conformance

import com.google.gson.JsonObject
import com.intellij.execution.executors.DefaultDebugExecutor
import com.intellij.execution.runners.ExecutionEnvironmentBuilder
import com.intellij.execution.runners.ProgramRunner
import com.intellij.execution.ui.RunContentDescriptor
import com.intellij.execution.ui.RunContentManager
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.command.WriteCommandAction
import com.intellij.openapi.fileEditor.FileEditorManager
import com.intellij.openapi.project.Project
import com.intellij.openapi.util.Disposer
import com.intellij.openapi.vfs.LocalFileSystem
import com.intellij.openapi.vfs.VirtualFile
import com.intellij.testFramework.PlatformTestUtil
import com.intellij.xdebugger.XDebugSession
import com.intellij.xdebugger.XDebuggerManager
import com.intellij.xdebugger.XDebuggerUtil
import com.intellij.xdebugger.breakpoints.XBreakpointProperties
import com.intellij.xdebugger.breakpoints.XLineBreakpoint
import com.intellij.xdebugger.frame.*
import com.intellij.xdebugger.impl.XDebugSessionImpl
import com.intellij.xdebugger.impl.XDebuggerUtilImpl
import org.ferretlang.jetbrains.daemon.FerretdBinary
import org.ferretlang.jetbrains.debugger.*
import java.nio.file.Path
import java.util.concurrent.CompletableFuture
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.selects.select

internal class NativeDebugDriver(private val project: Project) {
    private val executor = DefaultDebugExecutor.getDebugExecutorInstance()
    private val manager get() = XDebuggerManager.getInstance(project)
    private val runtime = NativeRuntimeSelection(project)
    private var source: VirtualFile? = null
    private var breakpoint: XLineBreakpoint<XBreakpointProperties<*>>? = null
    private var descriptor: RunContentDescriptor? = null
    private var session: XDebugSession? = null
    private var frame: XStackFrame? = null
    private var adapter: ProcessHandle? = null
    private var closed = false
    private var sessionId = ""
    private val generation get() = (requireNotNull(session).suspendContext as FerretSuspendContext).stack.stop.generation
    fun dispatch(method: String, p: JsonObject, event: (String, String, Any) -> Unit): Any {
        return when (method) {
            "open" -> onEdt {
                val path = Path.of(p["path"].asString)
                val file = requireNotNull(LocalFileSystem.getInstance().refreshAndFindFileByNioFile(path))
                FileEditorManager.getInstance(project).openFile(file, true)
                source = file
                runtime.configuration.sourcePath = file.path
                mapOf("path" to FileEditorManager.getInstance(project).selectedFiles.single().path, "workspace" to project.basePath)
            }
            "configure" -> onEdt { runtime.configure(Path.of(p["path"].asString)); emptyMap<String, Any>() }
            "discover" -> onEdt { runtime.catalog() }
            "select" -> onEdt { runtime.select(p["name"].asString) }
            "breakpoint" -> onEdt {
                val type = XDebuggerUtil.getInstance().findBreakpointType(FerretBreakpointType::class.java)
                WriteCommandAction.runWriteCommandAction(project) {
                    breakpoint = manager.breakpointManager.addLineBreakpoint(type, requireNotNull(source).url, p["line"].asInt, null)
                }
                emptyMap<String, Any>()
            }
            "launch" -> {
                val position = onEdt { launch() }
                val child = observeAdapterProcess(FerretdBinary.installed().resolve(), requireNotNull(runtime.path))
                adapter = child
                event("stopped", sessionId, position)
                mapOf("session" to sessionId, "pid" to child.pid())
            }
            "locals" -> onEdt {
                val active = requireNotNull(session)
                check(active.isSuspended && !active.isStopped) { "Debug session ended or resumed before Locals" }
                check(p["session"].asString == sessionId && generation == p["generation"].asLong &&
                    p["frame"].asString == "top-" + generation) { "Stale Locals handle" }
                RunContentManager.getInstance(project).toFrontRunContent(executor, requireNotNull(descriptor))
                val expected = requireNotNull(frame).equalityObject
                await("the original selected Debug frame") { active.currentStackFrame?.equalityObject == expected }
                val scopes = children(requireNotNull(active.currentStackFrame))
                val locals = children(scopes.topGroups.single { it.name == "Locals" })
                (0 until locals.size()).map { index ->
                    val node = DapTestValueNode()
                    locals.getValue(index).computePresentation(node, XValuePlace.TREE)
                    await("value presentation") { node.presentation.isCompleted }
                    val value = runBlocking { node.presentation.await() }
                    mapOf("name" to locals.getName(index), "type" to value.type, "display" to value.value)
                }
            }
            "stop" -> {
                val id = sessionId
                check(p["session"].asString == id && requireNotNull(adapter).isAlive)
                onEdt {
                    val active = requireNotNull(session)
                    check(active.isSuspended && !active.isStopped) { "Debug session ended before Stop" }
                    active.stop()
                    await("editor session termination") { active.isStopped && active.debugProcess.processHandler.isProcessTerminated }
                }
                event("terminated", id, emptyMap<String,Any>())
                val exited = requireNotNull(adapter).onExit().get(12, TimeUnit.SECONDS)
                check(!exited.isAlive)
                event("adapterExit", id, mapOf("pid" to exited.pid()))
                emptyMap<String,Any>()
            }
            "shutdown" -> onEdt { close(); emptyMap<String,Any>() }
            else -> error("Unknown driver operation: " + method)
        }
    }

    private fun launch(): Map<String, Any> {
        val started = CompletableFuture<RunContentDescriptor>()
        val environment = ExecutionEnvironmentBuilder.create(executor, runtime.configuration).build(object : ProgramRunner.Callback {
            override fun processStarted(descriptor: RunContentDescriptor) { started.complete(descriptor) }
            override fun processNotStarted(error: Throwable?) { started.completeExceptionally(error ?: IllegalStateException("Launch failed")) }
        })
        environment.runner.execute(environment)
        await("Debug executor startup") { started.isDone }
        val content = started.get().also { descriptor = it }
        await("breakpoint stop and selected frame") {
            manager.debugSessions.any { it.debugProcess.processHandler === content.processHandler && it.isSuspended && it.currentStackFrame != null }
        }
        val active = manager.debugSessions.single { it.debugProcess.processHandler === content.processHandler } as XDebugSessionImpl
        session = active
        sessionId = active.id.toString()
        frame = requireNotNull(active.currentStackFrame)
        val stop = (active.suspendContext as FerretSuspendContext).stack.stop
        val bp = requireNotNull(breakpoint)
        val pos = requireNotNull(active.currentPosition)
        return mapOf("frame" to "top-" + stop.generation, "generation" to stop.generation, "reason" to stop.reason,
            "verified" to (active.getBreakpointPresentation(bp)?.icon == XDebuggerUtilImpl.getVerifiedIcon(bp)),
            "position" to mapOf("path" to pos.file.path, "line" to pos.line))
    }

    private fun children(container: XValueContainer): XValueChildrenList {
        val node = DapTestCompositeNode()
        container.computeChildren(node)
        val result = CompletableFuture.supplyAsync {
            runBlocking(Dispatchers.Default) { select { node.children.onReceive { it }; node.errors.onReceive { error(it) } } }
        }
        try {
            await("XDebugger children") { result.isDone }
            return result.get()
        } finally { node.obsolete = true; node.children.close(); node.errors.close() }
    }

    private fun await(label: String, ready: () -> Boolean) =
        PlatformTestUtil.waitWithEventsDispatching("Waiting for " + label, ready, 15)

    private fun <T> onEdt(action: () -> T): T {
        val result = CompletableFuture<T>()
        ApplicationManager.getApplication().invokeAndWait { runCatching(action).fold(result::complete, result::completeExceptionally) }
        return result.get()
    }

    fun close() {
        if (closed) return
        closed = true
        try {
            descriptor?.let { content ->
                val handler = content.processHandler
                if (handler != null && !handler.isProcessTerminated) handler.destroyProcess()
                await("native cleanup") { handler == null || handler.isProcessTerminated }
                RunContentManager.getInstance(project).removeRunContent(executor, content)
                Disposer.dispose(content)
            }
        } finally {
            breakpoint?.let { bp -> WriteCommandAction.runWriteCommandAction(project) { manager.breakpointManager.removeBreakpoint(bp) } }
            source?.let { FileEditorManager.getInstance(project).closeFile(it) }
            runtime.close()
        }
    }
}
