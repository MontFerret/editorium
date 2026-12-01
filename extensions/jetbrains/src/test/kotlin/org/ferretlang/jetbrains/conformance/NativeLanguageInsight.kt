package org.ferretlang.jetbrains.conformance

import com.google.gson.JsonObject
import com.intellij.codeInsight.CodeInsightSettings
import com.intellij.codeInsight.actions.ReformatCodeProcessor
import com.intellij.codeInsight.completion.CodeCompletionHandlerBase
import com.intellij.codeInsight.completion.CompletionType
import com.intellij.codeInsight.lookup.Lookup
import com.intellij.codeInsight.lookup.LookupElementPresentation
import com.intellij.codeInsight.lookup.LookupManager
import com.intellij.codeInsight.lookup.impl.LookupImpl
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
import java.util.concurrent.CompletableFuture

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
}
