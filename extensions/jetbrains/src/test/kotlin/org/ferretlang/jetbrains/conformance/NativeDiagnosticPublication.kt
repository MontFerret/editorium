package org.ferretlang.jetbrains.conformance

import com.google.gson.JsonObject
import com.google.gson.JsonParser
import com.intellij.openapi.application.PathManager
import java.nio.file.Files
import java.nio.file.Path
import java.util.concurrent.TimeUnit

/** Reads the native client's own trace, including reports with zero diagnostics. */
internal class NativeDiagnosticPublication {
    private val directory = PathManager.getLogDir().resolve("language-services")
    // A reopening may reuse the same native version and contents.
    private val lastOpening = mutableMapOf<String, Pair<Path, Int>>()
    private val closedOpening = mutableMapOf<String, Pair<Path, Int>>()

    fun closed(uri: String) {
        lastOpening.remove(uri)?.let { closedOpening[uri] = it }
    }

    private var previousServer: Path? = null

    fun restarting() {
        previousServer = currentLog()
    }

    private fun currentLog(): Path? {
        if (!Files.isDirectory(directory)) return null
        return Files.list(directory).use { paths ->
            paths
                .filter { it.fileName.toString().startsWith("Ferret-") && it.fileName.toString().endsWith(".log") }
                .max(Comparator.naturalOrder())
                .orElse(null)
        }
    }

    fun await(
        uri: String,
        version: Int,
        text: String,
    ): JsonObject {
        val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(10)
        var last: String? = null
        while (System.nanoTime() < deadline) {
            val log = currentLog()
            if (log != null && log != previousServer) {
                var synced = false
                var report: JsonObject? = null
                // Inspect complete logger records only. The IDE can be writing the final line.
                val complete = Files.readAllBytes(log).toString(Charsets.UTF_8).substringBeforeLast('\n', "")
                var opening = -1
                val expired = closedOpening[uri]
                for ((index, line) in complete.lineSequence().withIndex()) {
                    val start = line.indexOf('{')
                    if (start < 0) continue
                    val message = JsonParser.parseString(line.substring(start)).asJsonObject
                    val method = message["method"]?.asString ?: continue
                    val params = message.getAsJsonObject("params") ?: continue
                    val doc = params.getAsJsonObject("textDocument")
                    if ((doc?.get("uri") ?: params["uri"])?.asString != uri) continue
                    when (method) {
                        "textDocument/didOpen", "textDocument/didChange" -> {
                            if (method == "textDocument/didOpen") opening = index
                            val sent =
                                doc["text"] ?: params
                                    .getAsJsonArray("contentChanges")
                                    ?.last()
                                    ?.asJsonObject
                                    ?.get("text")
                            synced = opening >= 0 && (log to opening) != expired && doc["version"].asInt == version && sent?.asString == text
                            report = null
                            last = "$method version ${doc["version"]}"
                        }

                        "textDocument/didClose" -> {
                            opening = -1
                            synced = false
                            report = null
                        }

                        "textDocument/publishDiagnostics" -> {
                            if (synced && params["version"]?.asInt == version) report = params
                            last = "$method version ${params["version"]}"
                        }
                    }
                }
                if (report != null) {
                    lastOpening[uri] = log to opening
                    return report
                }
            }
            Thread.sleep(25)
        }
        error("No current diagnostic publication for $uri at LSP version $version; last observation $last")
    }
}
