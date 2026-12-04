package org.ferretlang.jetbrains.conformance

import com.google.gson.JsonParser
import com.intellij.codeInsight.daemon.impl.HighlightInfo
import com.intellij.codeInsight.daemon.impl.HighlightInfoType
import com.intellij.openapi.editor.ex.RangeHighlighterEx
import com.intellij.openapi.editor.impl.DocumentMarkupModel
import com.intellij.openapi.editor.markup.HighlighterLayer
import com.intellij.openapi.editor.markup.HighlighterTargetArea
import com.intellij.testFramework.fixtures.BasePlatformTestCase
import com.intellij.testFramework.fixtures.impl.CodeInsightTestFixtureImpl
import org.junit.Assert.assertThrows as expectFailure

class NativeDiagnosticHighlightsTest : BasePlatformTestCase() {
    fun testReadsPublishedMarkupWithoutRunningAnotherPass() {
        myFixture.configureByText("invalid.txt", "return )")
        val doc = myFixture.editor.document
        val model = DocumentMarkupModel.forDocument(doc, project, true)
        fun addError(): RangeHighlighterEx {
            val info = HighlightInfo.newHighlightInfo(HighlightInfoType.ERROR).range(7, 8).description("Expected expression").createUnconditionally()
            val marker = model.addRangeHighlighter(
                null, 7, 8, HighlighterLayer.ERROR, HighlighterTargetArea.EXACT_RANGE,
            ) as RangeHighlighterEx
            marker.errorStripeTooltip = info
            info.highlighter = marker
            return marker
        }
        val published = JsonParser.parseString(
            """{"diagnostics":[{"severity":1,"message":"Expected expression","range":{"start":{"line":0,"character":7},"end":{"line":0,"character":8}}}]}""",
        ).asJsonObject
        val empty = JsonParser.parseString("""{"diagnostics":[]}""").asJsonObject
        CodeInsightTestFixtureImpl.disableInstantiateAndRunIn<RuntimeException> {
            val first = addError()
            val observed = observeDiagnosticHighlights(project, doc, published).single()
            assertEquals(NativeDiagnosticHighlight.Position(0, 7), observed.range.start)
            assertEquals(NativeDiagnosticHighlight.Position(0, 8), observed.range.end)
            val second = addError()
            val duplicate = expectFailure(IllegalStateException::class.java) { observeDiagnosticHighlights(project, doc, published) }
            assertTrue(duplicate.message.orEmpty().contains("differ from the editor highlights"))
            model.removeHighlighter(second)
            assertEquals(listOf(observed), observeDiagnosticHighlights(project, doc, published))
            model.removeHighlighter(first)
            assertEmpty(observeDiagnosticHighlights(project, doc, empty))
        }
    }
}
