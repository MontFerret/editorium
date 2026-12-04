package org.ferretlang.jetbrains.conformance

import com.google.gson.Gson
import com.google.gson.JsonObject
import com.intellij.codeHighlighting.TextEditorHighlightingPassRegistrar
import com.intellij.openapi.application.ApplicationInfo
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.vfs.LocalFileSystem
import com.intellij.testFramework.PsiTestUtil
import com.intellij.testFramework.HeavyPlatformTestCase
import com.intellij.testFramework.PlatformTestUtil
import com.intellij.testFramework.replaceService
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import org.ferretlang.jetbrains.debugger.FerretDapSession
import org.ferretlang.jetbrains.debugger.FerretDebugLauncher
import java.io.IOException
import java.net.InetSocketAddress
import java.net.Socket
import java.nio.file.Path
import java.util.concurrent.CompletableFuture
import java.util.concurrent.atomic.AtomicReference

class NativeDriverTest : HeavyPlatformTestCase() {
    override fun isCreateDirectoryBasedProject() = true
    override fun getProjectDirOrFile(isDirectoryBasedProject: Boolean): Path = Path.of(System.getenv("EDITORIUM_WORKSPACE"))

    fun testServeDriver() {
        val case = System.getenv("EDITORIUM_CASE")
        val domain = case.substringBefore('.')
        if (domain == "language") {
            val content = Path.of(System.getenv("EDITORIUM_WORKSPACE"), "language")
            val root = requireNotNull(LocalFileSystem.getInstance().refreshAndFindFileByNioFile(content))
            PsiTestUtil.addContentRoot(module, root)
            // A heavy fixture opens its first file before the workbench normally registers LSP markup.
            TextEditorHighlightingPassRegistrar.getInstance(project)
        }
        val runtime = domain == "runtime"
        val documents = if (domain in setOf("language", "execution", "runtime")) NativeLanguageDriver(project) else null
        val nativeDebugger = domain == "debugger" && case != "debugger.wire.breakpoint-inspection"
        val debugScope = if (nativeDebugger) CoroutineScope(SupervisorJob() + Dispatchers.Default) else null
        val adapter = debugScope?.let { scope ->
            val observed = AtomicReference<ObservedDebugProcess>()
            project.replaceService(FerretDebugLauncher::class.java, FerretDebugLauncher.testing(scope) { launch, listener ->
                FerretDapSession(launch, listener, startProcess = { command ->
                    ObservedDebugProcess(ProcessBuilder(command).start()).also(observed::set)
                })
            }, testRootDisposable)
            observed
        }
        val debug = if (domain != "language") NativeDebugDriver(project, runtime, adapter) else null
        val socket = Socket()
        val execution = AtomicReference<NativeExecutionDriver>()
        val worker = CompletableFuture.runAsync {
            val address = System.getenv("EDITORIUM_BRIDGE").split(':')
            socket.connect(InetSocketAddress(address[0], address[1].toInt()), 10000)
            socket.soTimeout = 60000
            val input = socket.getInputStream().bufferedReader()
            val output = socket.getOutputStream().bufferedWriter()
            val json = Gson()
            fun send(value: Any) = synchronized(output) {
                if (!socket.isClosed) {
                    output.write(json.toJson(value))
                    output.newLine()
                    output.flush()
                }
            }
            val emit = { event: String, session: String, data: Any ->
                try {
                    send(mapOf("event" to event, "session" to session, "data" to data))
                } catch (_: IOException) {
                    socket.close()
                }
            }
            val run = if (domain == "execution" || runtime) NativeExecutionDriver(project, requireNotNull(documents), emit) {
                requireNotNull(debug).selection
            } else null
            execution.set(run)
            val debugOps = listOf("open", "configure", "discover", "select", "breakpoint", "launch", "locals", "stop", "shutdown")
            val operations = when (domain) {
                "language" -> requireNotNull(documents).operations
                "execution", "runtime" -> debugOps + requireNotNull(documents).operations.filter { it.startsWith("document.") } +
                    NativeExecutionDriver.operations + if (runtime) listOf("runtime.reload", "runtime.processes") else emptyList()
                else -> if (nativeDebugger) debugOps + NativeDebugSession.operations + "runtime.reload" else debugOps
            }
            send(mapOf("token" to System.getenv("EDITORIUM_TOKEN"), "protocol" to 1, "editor" to "jetbrains",
                "version" to ApplicationInfo.getInstance().build.asString(), "operations" to operations))
            while (true) {
                val line = input.readLine() ?: error("Runner disconnected before shutdown")
                check(line.length < 65536) { "Driver request too large" }
                val request = json.fromJson(line, JsonObject::class.java)
                val method = request["method"].asString
                val id = request["id"].asLong
                try {
                    val params = request["params"]?.takeIf { it.isJsonObject }?.asJsonObject ?: JsonObject()
                    val result = when {
                        method == "shutdown" && run != null -> {
                            ApplicationManager.getApplication().invokeAndWait { run.close() }
                            requireNotNull(documents).dispatch(method, params)
                            requireNotNull(debug).dispatch(method, params, emit)
                        }
                        method.startsWith("execution.") -> requireNotNull(run).dispatch(method, params)
                        domain == "language" || method.startsWith("document.") -> requireNotNull(documents).dispatch(method, params)
                        else -> requireNotNull(debug).dispatch(method, params, emit)
                    }
                    send(mapOf("id" to id, "result" to result))
                    if (method == "shutdown") break
                } catch (e: Exception) {
                    send(mapOf("id" to id, "error" to e.stackTraceToString()))
                    if (method == "shutdown") throw e
                } catch (e: AssertionError) {
                    send(mapOf("id" to id, "error" to e.stackTraceToString()))
                    throw e
                }
            }
        }
        try {
            PlatformTestUtil.waitWithEventsDispatching("Runner did not complete the native session", { worker.isDone }, 180)
            worker.get()
        } finally {
            socket.close()
            try { execution.get()?.close() } finally {
                try { debug?.close() } finally {
                    debugScope?.cancel()
                    documents?.close()
                }
            }
            PlatformTestUtil.dispatchAllEventsInIdeEventQueue()
        }
    }
}
