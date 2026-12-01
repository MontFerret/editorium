package org.ferretlang.jetbrains.conformance

import com.intellij.execution.process.OSProcessUtil
import com.intellij.openapi.util.SystemInfoRt
import org.ferretlang.jetbrains.daemon.FerretdBinary
import java.nio.file.Files
import java.nio.file.Path

/** Identify only the pinned executable running the LSP subcommand in this test host. */
internal fun observeLanguageProcess(): ProcessHandle? {
    val executable = FerretdBinary.installed().resolve()
    val processes = if (SystemInfoRt.isWindows) OSProcessUtil.getProcessList().associateBy { it.pid.toLong() } else emptyMap()
    val matches = ProcessHandle.current().descendants().use { children ->
        children.filter { child ->
            val info = child.info()
            info.command().filter { Files.isSameFile(executable, Path.of(it)) }.isPresent
        }.filter { child ->
            val arguments = if (SystemInfoRt.isWindows) windowsProcessArguments(processes[child.pid()]?.commandLine)
                else child.info().arguments().orElse(null)?.toList()
            requireNotNull(arguments) { "Cannot read arguments for daemon " + child.pid() } == listOf("lsp")
        }.toList()
    }
    check(matches.size <= 1) { "Multiple live Ferret language servers: $matches" }
    return matches.singleOrNull()
}
