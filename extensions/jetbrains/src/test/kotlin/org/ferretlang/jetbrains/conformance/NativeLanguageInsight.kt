package org.ferretlang.jetbrains.conformance

import com.google.gson.JsonObject
import com.google.gson.JsonParser
import com.intellij.codeInsight.CodeInsightSettings
import com.intellij.codeInsight.actions.ReformatCodeProcessor
import com.intellij.codeInsight.completion.CodeCompletionHandlerBase
import com.intellij.codeInsight.completion.CompletionType
import com.intellij.codeInsight.lookup.Lookup
import com.intellij.codeInsight.lookup.LookupElementPresentation
import com.intellij.codeInsight.lookup.LookupManager
import com.intellij.codeInsight.lookup.impl.LookupImpl
import com.intellij.ide.structureView.StructureViewTreeElement
import com.intellij.ide.structureView.TreeBasedStructureViewBuilder
import com.intellij.lang.documentation.ide.IdeDocumentationTargetProvider
import com.intellij.openapi.application.readAction
import com.intellij.openapi.fileEditor.FileDocumentManager
import com.intellij.openapi.fileEditor.FileEditorManager
import com.intellij.testFramework.EditorTestUtil
import com.intellij.openapi.editor.Editor
import com.intellij.openapi.project.Project
import com.intellij.openapi.util.text.StringUtil
import com.intellij.platform.backend.documentation.DocumentationData
import com.intellij.psi.PsiDocumentManager
import com.intellij.testFramework.PlatformTestUtil
import kotlinx.coroutines.runBlocking
import java.nio.file.Files
import java.nio.file.Path
import java.util.concurrent.CompletableFuture
import java.util.concurrent.TimeUnit

internal class NativeLanguageInsight(
    private val project: Project,
) {
    fun perform(
        method: String,
        editor: Editor,
        p: JsonObject,
        at: Int?,
    ): Map<String, Any> {
        val psi = requireNotNull(PsiDocumentManager.getInstance(project).getPsiFile(editor.document))
        if (at != null) editor.caretModel.moveToOffset(at)
        return when (method) {
            "hover" -> {
                val result =
                    CompletableFuture.supplyAsync {
                        runBlocking {
                            readAction {
                                IdeDocumentationTargetProvider
                                    .getInstance(project)
                                    .documentationTargets(editor, psi, requireNotNull(at))
                                    .mapNotNull { it.computeDocumentation() as? DocumentationData }
                                    .joinToString("\n") { StringUtil.stripHtml(it.html, true) }
                            }
                        }
                    }
                PlatformTestUtil.waitWithEventsDispatching("Quick Documentation", result::isDone, 12)
                mapOf("hover" to result.get())
            }

            "definition" -> {
                val before = editor.caretModel.offset
                val files = FileEditorManager.getInstance(project)
                EditorTestUtil.executeAction(editor, "GotoDeclaration")
                PlatformTestUtil.waitWithEventsDispatching("Go to Declaration", {
                    val current = files.selectedTextEditor
                    current != null && (current !== editor || current.caretModel.offset != before)
                }, 12)
                val target = requireNotNull(files.selectedTextEditor)
                val file = requireNotNull(FileDocumentManager.getInstance().getFile(target.document))
                val offset = target.caretModel.offset
                val line = target.document.getLineNumber(offset)
                val column = offset - target.document.getLineStartOffset(line)
                mapOf("target" to mapOf("path" to file.toNioPath().toString(), "position" to mapOf("line" to line, "column" to column)))
            }

            "signature" -> {
                val document = editor.document
                val offset = requireNotNull(at)
                val line = document.getLineNumber(offset)
                val column = offset - document.getLineStartOffset(line)
                val log = requireNotNull(NativeDiagnosticPublication().currentLog())
                val baseline = Files.readString(log).lineSequence().count() - 1
                EditorTestUtil.executeAction(editor, "ParameterInfo")
                val reply = CompletableFuture.supplyAsync {
                    signatureLabels(log, baseline, psi.virtualFile.url, line, column)
                }
                PlatformTestUtil.waitWithEventsDispatching("Parameter Info response", reply::isDone, 10)
                mapOf("signatures" to reply.get())
            }

            "symbols" -> outline(editor, p["label"].asString)

            "completion", "completion.accept" -> {
                val settings = CodeInsightSettings.getInstance()
                val original = settings.AUTOCOMPLETE_ON_CODE_COMPLETION
                settings.AUTOCOMPLETE_ON_CODE_COMPLETION = false
                try {
                    CodeCompletionHandlerBase.createHandler(CompletionType.BASIC).invokeCompletion(project, editor)
                    val lookup = LookupManager.getActiveLookup(editor) as? LookupImpl ?: return mapOf("candidates" to emptyList<String>())
                    try {
                        val items =
                            lookup.items.filter {
                                it.`object`.javaClass.name
                                    .startsWith("com.intellij.platform.lsp.")
                            }
                        if (method == "completion.accept") {
                            val selected = items.single { it.lookupString == p["label"].asString }
                            lookup.finishLookup(Lookup.NORMAL_SELECT_CHAR, selected)
                        }
                        mapOf(
                            "candidates" to
                                items.map { item ->
                                    LookupElementPresentation().also(item::renderElement).itemText ?: item.lookupString
                                },
                        )
                    } finally {
                        if (!lookup.isLookupDisposed) lookup.hideLookup(true)
                    }
                } finally {
                    settings.AUTOCOMPLETE_ON_CODE_COMPLETION = original
                }
            }

            "format" -> {
                ReformatCodeProcessor(psi, false).runWithoutProgress()
                emptyMap()
            }

            else -> {
                error("Unknown language operation: $method")
            }
        }
    }

    private fun outline(editor: Editor, label: String): Map<String, Any> {
        val manager = FileEditorManager.getInstance(project)
        val file = requireNotNull(FileDocumentManager.getInstance().getFile(editor.document))
        var labels = emptyList<String>()
        var target: StructureViewTreeElement? = null
        PlatformTestUtil.waitWithEventsDispatching("File Structure symbol $label", {
            val builder = manager.getSelectedEditor(file)?.structureViewBuilder as? TreeBasedStructureViewBuilder
            if (builder == null) {
                false
            } else {
                val model = builder.createStructureViewModel(editor)
                try {
                    val items = structureItems(model.root)
                    labels = items.mapNotNull { it.presentation.presentableText }
                    target = items.firstOrNull { it.presentation.presentableText == label }
                    target?.navigate(true)
                    target != null
                } finally {
                    model.dispose()
                }
            }
        }, 12)
        val selected = requireNotNull(manager.selectedTextEditor)
        val offset = selected.caretModel.offset
        val line = selected.document.getLineNumber(offset)
        return mapOf(
            "symbols" to labels,
            "target" to mapOf(
                "path" to file.toNioPath().toString(),
                "position" to mapOf("line" to line, "column" to offset - selected.document.getLineStartOffset(line)),
            ),
        )
    }

    private fun structureItems(root: StructureViewTreeElement): List<StructureViewTreeElement> =
        root.children.filterIsInstance<StructureViewTreeElement>().flatMap { listOf(it) + structureItems(it) }

    /** Parameter Info is a native action. Observe its correlated reply in the IDE trace. */
    private fun signatureLabels(log: Path, baseline: Int, uri: String, line: Int, column: Int): List<String> {
        val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(8)
        while (System.nanoTime() < deadline) {
            var id: String? = null
            val records = Files.readString(log).substringBeforeLast('\n', "").lineSequence().drop(baseline)
            for (record in records) {
                val start = record.indexOf('{')
                if (start < 0) continue
                val message = JsonParser.parseString(record.substring(start)).asJsonObject
                if (message["method"]?.asString == "textDocument/signatureHelp") {
                    val params = message.getAsJsonObject("params")
                    val position = params.getAsJsonObject("position")
                    if (params.getAsJsonObject("textDocument")["uri"].asString == uri &&
                        position["line"].asInt == line && position["character"].asInt == column
                    ) {
                        id = message["id"].asString
                    }
                } else if (id != null && message["id"]?.asString == id && message.has("result")) {
                    val result = message["result"]
                    return if (result.isJsonNull) emptyList()
                    else result.asJsonObject.getAsJsonArray("signatures").map { it.asJsonObject["label"].asString }
                }
            }
            Thread.sleep(25)
        }
        error("Parameter Info did not receive a reply at $uri:$line:$column")
    }
}
