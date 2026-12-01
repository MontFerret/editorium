package org.ferretlang.jetbrains.conformance

import com.google.gson.Gson
import com.google.gson.JsonObject
import com.intellij.openapi.application.ApplicationInfo
import com.intellij.openapi.vfs.LocalFileSystem
import com.intellij.testFramework.PsiTestUtil
import com.intellij.testFramework.HeavyPlatformTestCase
import com.intellij.testFramework.PlatformTestUtil
import java.net.InetSocketAddress
import java.net.Socket
import java.nio.file.Path
import java.util.concurrent.CompletableFuture

class NativeDriverTest : HeavyPlatformTestCase() {
    override fun isCreateDirectoryBasedProject() = true
    override fun getProjectDirOrFile(isDirectoryBasedProject: Boolean): Path = Path.of(System.getenv("EDITORIUM_WORKSPACE"))

    fun testServeDriver() {
        val language = if (System.getenv("EDITORIUM_CASE").startsWith("language.")) {
            val content = Path.of(System.getenv("EDITORIUM_WORKSPACE"), "language")
            val root = requireNotNull(LocalFileSystem.getInstance().refreshAndFindFileByNioFile(content))
            PsiTestUtil.addContentRoot(module, root)
            NativeLanguageDriver(project)
        } else null
        val driver = if (language == null) NativeDebugDriver(project) else null
        val socket = Socket()
        val worker = CompletableFuture.runAsync {
            val address = System.getenv("EDITORIUM_BRIDGE").split(':')
            socket.connect(InetSocketAddress(address[0], address[1].toInt()), 10000)
            socket.soTimeout = 60000
            val input = socket.getInputStream().bufferedReader()
            val output = socket.getOutputStream().bufferedWriter()
            val json = Gson()
            fun send(value: Any) {
                output.write(json.toJson(value))
                output.newLine()
                output.flush()
            }
            send(mapOf("token" to System.getenv("EDITORIUM_TOKEN"), "protocol" to 1, "editor" to "jetbrains",
                "version" to ApplicationInfo.getInstance().build.asString(), "operations" to
                    (language?.operations ?: listOf("open", "configure", "discover", "select", "breakpoint", "launch", "locals", "stop", "shutdown"))))
            while (true) {
                val line = input.readLine() ?: error("Runner disconnected before shutdown")
                check(line.length < 65536) { "Driver request too large" }
                val request = json.fromJson(line, JsonObject::class.java)
                val method = request["method"].asString
                val id = request["id"].asLong
                try {
                    val params = request["params"]?.takeIf { it.isJsonObject }?.asJsonObject ?: JsonObject()
                    val result = language?.dispatch(method, params) ?: requireNotNull(driver).dispatch(method, params) { event, session, data ->
                        send(mapOf("event" to event, "session" to session, "data" to data))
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
            driver?.close()
            language?.close()
            PlatformTestUtil.dispatchAllEventsInIdeEventQueue()
        }
    }
}
