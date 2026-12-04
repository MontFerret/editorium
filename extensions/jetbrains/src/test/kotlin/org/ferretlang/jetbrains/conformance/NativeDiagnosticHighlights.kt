package org.ferretlang.jetbrains.conformance

import com.google.gson.JsonObject
import com.intellij.codeInsight.daemon.impl.DaemonCodeAnalyzerImpl
import com.intellij.lang.annotation.HighlightSeverity
import com.intellij.openapi.editor.Document
import com.intellij.openapi.project.Project
import com.intellij.testFramework.PlatformTestUtil

internal data class NativeDiagnosticHighlight(
    val severity: String,
    val message: String?,
    val range: Range,
) {
    data class Position(val line: Int, val column: Int)
    data class Range(val start: Position, val end: Position)
}

/** Reads the document markup installed by the native LSP refresh on the EDT. */
internal fun observeDiagnosticHighlights(
    project: Project,
    document: Document,
    publication: JsonObject,
): List<NativeDiagnosticHighlight> {
    fun position(offset: Int): NativeDiagnosticHighlight.Position {
        val line = document.getLineNumber(offset)
        return NativeDiagnosticHighlight.Position(line, offset - document.getLineStartOffset(line))
    }

    fun publishedPosition(position: JsonObject) =
        NativeDiagnosticHighlight.Position(position["line"].asInt, position["character"].asInt)

    val expected = publication.getAsJsonArray("diagnostics").mapNotNull { value ->
        val item = value.asJsonObject
        val severity = when (item["severity"].asInt) {
            1 -> "error"
            2 -> "warning"
            else -> return@mapNotNull null
        }
        val range = item.getAsJsonObject("range")
        NativeDiagnosticHighlight(
            severity,
            item["message"].asString,
            NativeDiagnosticHighlight.Range(publishedPosition(range.getAsJsonObject("start")), publishedPosition(range.getAsJsonObject("end"))),
        )
    }

    var visible = emptyList<NativeDiagnosticHighlight>()
    val describe = { "Published diagnostics $expected differ from the editor highlights $visible" }
    PlatformTestUtil.waitWithEventsDispatching(describe, {
        visible = DaemonCodeAnalyzerImpl.getHighlights(document, HighlightSeverity.WARNING, project).map {
            NativeDiagnosticHighlight(
                it.severity.name.lowercase(),
                it.description,
                NativeDiagnosticHighlight.Range(position(it.startOffset), position(it.endOffset)),
            )
        }
        if (expected.isEmpty()) visible.isEmpty() else expected.all { it in visible }
    }, 12)
    // Once this publication is visible, a second identical marker must fail immediately.
    check(visible.groupingBy { it }.eachCount() == expected.groupingBy { it }.eachCount(), describe)
    return visible
}
