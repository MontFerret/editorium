package org.ferretlang.jetbrains.conformance

import com.google.gson.JsonObject
import com.intellij.codeInsight.daemon.impl.HighlightInfo
import com.intellij.lang.annotation.HighlightSeverity
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.command.WriteCommandAction
import com.intellij.openapi.editor.Document
import com.intellij.openapi.editor.Editor
import com.intellij.openapi.fileEditor.FileDocumentManager
import com.intellij.openapi.fileEditor.FileEditorManager
import com.intellij.openapi.fileEditor.OpenFileDescriptor
import com.intellij.openapi.project.Project
import com.intellij.openapi.util.Disposer
import com.intellij.openapi.vfs.LocalFileSystem
import com.intellij.openapi.vfs.VfsUtil
import com.intellij.openapi.vfs.VirtualFile
import com.intellij.platform.lsp.api.LspClient
import com.intellij.platform.lsp.api.LspClientManager
import com.intellij.platform.lsp.api.LspClientManagerListener
import com.intellij.platform.lsp.api.LspServerState
import com.intellij.psi.PsiDocumentManager
import com.intellij.testFramework.PlatformTestUtil
import com.intellij.testFramework.fixtures.impl.CodeInsightTestFixtureImpl
import org.ferretlang.jetbrains.lsp.FerretLspIntegrationProvider
import java.io.IOException
import java.nio.file.Path
import java.util.concurrent.CompletableFuture
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.TimeUnit

internal class NativeLanguageDriver(
    private val project: Project,
) {
    val operations =
        listOf(
            "document.open",
            "document.create",
            "document.read",
            "document.edit",
            "document.save",
            "document.close",
            "diagnostics",
            "completion",
            "completion.accept",
            "hover",
            "definition",
            "highlighting",
            "format",
            "server.status",
            "server.restart",
            "server.disrupt",
            "shutdown",
        )
    private val files = FileEditorManager.getInstance(project)
    private val documents = FileDocumentManager.getInstance()
    private val clientManager = LspClientManager.getInstance(project)
    private val lifetime = Disposer.newDisposable()
    private val publications = ConcurrentHashMap<VirtualFile, Pair<LspClient, Long>>()
    private val opened = mutableMapOf<String, VirtualFile>()
    private var next = 0
    private var closed = false
    private val trace = NativeDiagnosticPublication()
    private val insight = NativeLanguageInsight(project)

    init {
        clientManager.addListener(
            object : LspClientManagerListener {
                override fun diagnosticsReceived(
                    lspClient: LspClient,
                    file: VirtualFile,
                ) {
                    if (lspClient.providerClass == FerretLspIntegrationProvider::class.java) {
                        documents.getCachedDocument(file)?.let { publications[file] = lspClient to it.modificationStamp }
                    }
                }
            },
            lifetime,
        )
    }

    fun dispatch(
        method: String,
        p: JsonObject,
    ): Any {
        if (method == "server.status") return mapOf("pid" to (observeLanguageProcess()?.pid() ?: 0))
        if (method == "server.restart" || method == "server.disrupt") {
            val old = observeLanguageProcess()
            p["pid"]?.let { check(it.asLong == old?.pid()) }
            if (old != null) trace.restarting()
            publications.clear()
            val failedClient =
                if (method == "server.disrupt") {
                    val current =
                        edt {
                            clientManager.getClients(FerretLspIntegrationProvider::class.java).single {
                                it.state == LspServerState.Running
                            }
                        }
                    check(requireNotNull(old).destroyForcibly())
                    current
                } else {
                    edt { clientManager.stopAndRestartClientsIfNeeded(FerretLspIntegrationProvider::class.java) }
                    null
                }
            old?.onExit()?.get(12, TimeUnit.SECONDS)
            if (failedClient != null) {
                edt {
                    PlatformTestUtil.waitWithEventsDispatching("Native LSP failure", {
                        failedClient.state == LspServerState.ShutdownUnexpectedly
                    }, 12)
                }
                return mapOf("pid" to requireNotNull(old).pid(), "failure" to failedClient.state.name)
            }
            return mapOf("pid" to (old?.pid() ?: 0))
        }
        if (method == "document.open" || method == "document.create") {
            val workspace = Path.of(System.getenv("EDITORIUM_WORKSPACE"))
            val path = Path.of(p["path"].asString).normalize()
            require(path.startsWith(workspace))
            val file = if (method == "document.create") {
                edt {
                    WriteCommandAction.writeCommandAction(project).compute<VirtualFile, IOException> {
                        val parent = VfsUtil.createDirectories(path.parent.toString())
                        parent.createChildData(this, path.fileName.toString())
                    }
                }
            } else {
                requireNotNull(LocalFileSystem.getInstance().refreshAndFindFileByNioFile(path))
            }
            return edt {
                val editor = requireNotNull(files.openTextEditor(OpenFileDescriptor(project, file), true))
                val handle = (++next).toString()
                opened[handle] = file
                snapshot(handle, file, editor.document)
            }
        }
        if (method == "shutdown") {
            return edt {
                close()
                emptyMap<String, Any>()
            }
        }
        return edt {
            val handle = p["handle"].asString
            val (file, d) = document(p)
            val editor = requireNotNull(files.openTextEditor(OpenFileDescriptor(project, file), true))
            val details =
                when (method) {
                    "document.close" -> {
                        val result = snapshot(handle, file, d)
                        publications[file]?.first?.getDocumentIdentifier(file)?.uri?.let(trace::closed)
                        files.closeFile(file)
                        check(!files.isFileOpen(file))
                        opened.remove(handle)
                        publications.remove(file)
                        return@edt result
                    }

                    "document.edit" -> {
                        val range = p.getAsJsonObject("range")
                        val start = range?.let { offset(d, it.getAsJsonObject("start")) } ?: 0
                        val end = range?.let { offset(d, it.getAsJsonObject("end")) } ?: d.textLength
                        WriteCommandAction.runWriteCommandAction(project) { d.replaceString(start, end, p["text"].asString) }
                        PsiDocumentManager.getInstance(project).commitDocument(d)
                        emptyMap()
                    }

                    "document.save" -> {
                        documents.saveDocument(d)
                        emptyMap()
                    }

                    "document.read" -> {
                        emptyMap()
                    }

                    "diagnostics" -> diagnostics(editor, file)
                    "highlighting" -> highlighting(editor, p)
                    else -> {
                        insight.perform(method, editor, p, p.getAsJsonObject("position")?.let { offset(d, it) })
                    }
                }
            snapshot(handle, file, d) + details
        }
    }

    fun read(p: JsonObject): Map<String, Any> = edt {
        val (file, doc) = document(p)
        snapshot(p["handle"].asString, file, doc)
    }

    private fun document(p: JsonObject): Pair<VirtualFile, Document> {
        val file = requireNotNull(opened[p["handle"].asString])
        check(files.isFileOpen(file))
        val doc = requireNotNull(documents.getDocument(file))
        check(doc.modificationStamp.toString() == p["revision"].asString) { "Stale document revision" }
        return file to doc
    }

    private fun diagnostics(editor: Editor, file: VirtualFile): Map<String, Any> {
        val d = editor.document
        PlatformTestUtil
            .waitWithEventsDispatching("Waiting for Ferret diagnostics for ${file.path} revision ${d.modificationStamp}", {
                val publication = publications[file]
                publication?.second == d.modificationStamp &&
                    publication.first in clientManager.getClients(FerretLspIntegrationProvider::class.java)
            }, 12)
        val client = requireNotNull(publications[file]).first
        val uri = requireNotNull(client.getDocumentIdentifier(file)).uri
        val version = client.getDocumentVersion(d)
        val contents = d.text
        val receipt = CompletableFuture.supplyAsync { trace.await(uri, version, contents) }
        PlatformTestUtil.waitWithEventsDispatching("Versioned diagnostic publication", receipt::isDone, 12)
        val report = receipt.get()
        val visible =
            highlights(editor).filter { it.severity >= HighlightSeverity.WARNING }.map {
                mapOf(
                    "severity" to it.severity.name.lowercase(),
                    "message" to it.description,
                    "range" to mapOf("start" to position(d, it.startOffset), "end" to position(d, it.endOffset)),
                )
            }
        val published = report.getAsJsonArray("diagnostics").map { it.asJsonObject }.filter { it["severity"].asInt in 1..2 }
        check(
            published.size == visible.size,
        ) { "Published diagnostics $published differ from the editor highlights $visible" }
        return mapOf("diagnostics" to visible, "analysisVersion" to version)
    }

    private fun highlighting(editor: Editor, p: JsonObject): Map<String, Any> {
        val d = editor.document
        val infos = highlights(editor)
        return mapOf(
            "categories" to
                p.getAsJsonArray("positions").map { pos ->
                    val at = offset(d, pos.asJsonObject)
                    val keys =
                        infos.filter { at in it.startOffset until it.endOffset }.mapNotNull {
                            it.forcedTextAttributesKey
                                ?.externalName
                        }
                    keys.firstNotNullOfOrNull { key ->
                        when (key) {
                            "DEFAULT_KEYWORD" -> "keyword"
                            "DEFAULT_STRING" -> "string"
                            "DEFAULT_NUMBER" -> "number"
                            "DEFAULT_LINE_COMMENT" -> "comment"
                            "DEFAULT_LOCAL_VARIABLE", "DEFAULT_IDENTIFIER" -> "identifier"
                            else -> null
                        }
                    } ?: keys.toString()
                },
        )
    }

    private fun highlights(editor: Editor): List<HighlightInfo> {
        val psi = requireNotNull(PsiDocumentManager.getInstance(project).getPsiFile(editor.document))
        return CodeInsightTestFixtureImpl.instantiateAndRun(psi, editor, intArrayOf(), false)
    }

    private fun offset(
        d: Document,
        p: JsonObject,
    ): Int {
        val line = p["line"].asInt
        val col = p["column"].asInt
        val start = d.getLineStartOffset(line)
        require(col in 0..(d.getLineEndOffset(line) - start))
        return start + col
    }

    private fun position(
        d: Document,
        offset: Int,
    ): Map<String, Int> {
        val line = d.getLineNumber(offset)
        return mapOf("line" to line, "column" to offset - d.getLineStartOffset(line))
    }

    private fun snapshot(
        handle: String,
        file: VirtualFile,
        d: Document,
    ): Map<String, Any> =
        mapOf(
            "handle" to handle,
            "path" to file.toNioPath().toString(),
            "uri" to file.url,
            "revision" to d.modificationStamp.toString(),
            "text" to d.text,
            "dirty" to documents.isDocumentUnsaved(d),
            "language" to file.fileType.name,
        )

    private fun <T> edt(action: () -> T): T {
        val result = CompletableFuture<T>()
        ApplicationManager.getApplication().invokeAndWait { runCatching(action).fold(result::complete, result::completeExceptionally) }
        return result.get()
    }

    fun close() {
        if (closed) return
        closed = true
        Disposer.dispose(lifetime)
        opened.values.forEach(files::closeFile)
        opened.clear()
    }
}
