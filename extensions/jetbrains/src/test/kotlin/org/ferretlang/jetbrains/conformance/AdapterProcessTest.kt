package org.ferretlang.jetbrains.conformance

import com.intellij.openapi.util.SystemInfoRt
import java.nio.file.Path
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Assume.assumeTrue
import org.junit.Test

class AdapterProcessTest {
    private val config = Path.of("workspace with spaces", "runtimes.json")
    private val dap = listOf("dap", "--runtime-config", config.toString())

    @Test fun matchesTheOnlyAdapterForThisConfiguration() {
        assertEquals(3L, adapterPid(mapOf(1L to listOf("serve"), 2L to dap.dropLast(1) + "other.json", 3L to dap), config))
    }

    @Test fun rejectsMissingAndAmbiguousEvidence() {
        for (candidates in listOf(mapOf(1L to listOf("serve")), mapOf(1L to null, 2L to dap), mapOf(1L to dap, 2L to dap))) {
            assertThrows(IllegalStateException::class.java) { adapterPid(candidates, config) }
        }
    }

    @Test fun decodesQuotedWindowsPaths() {
        assumeTrue(SystemInfoRt.isWindows)
        assertEquals(dap, windowsProcessArguments("\"C:\\plugin dir\\ferretd.exe\" dap --runtime-config \"$config\""))
    }
}
