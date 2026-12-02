package org.ferretlang.jetbrains.conformance

import com.intellij.execution.process.OSProcessUtil
import com.intellij.openapi.util.SystemInfoRt
import com.sun.jna.platform.win32.Shell32Util
import java.nio.file.Files
import java.nio.file.Path

internal fun observeAdapterProcess(executable: Path, config: Path): ProcessHandle {
    val children = observeDaemonChildren(executable)
    val pid = adapterPid(children.mapKeys { it.key.pid() }, config)
    return children.keys.single { it.pid() == pid }.also { check(it.isAlive) { "Adapter $pid already exited" } }
}

internal fun observeDaemonChildren(executable: Path): Map<ProcessHandle, List<String>?> {
    val children = ProcessHandle.current().children().use { stream ->
        stream.filter { child ->
            child.info().command().filter { Files.isSameFile(Path.of(it), executable) }.isPresent
        }.toList()
    }
    // The Windows JDK exposes the executable but omits argv. Read the OS
    // command line for these same direct children, off the IDE event thread.
    return if (SystemInfoRt.isWindows) {
        val processes = OSProcessUtil.getProcessList().associateBy { it.pid.toLong() }
        children.associateWith { windowsProcessArguments(processes[it.pid()]?.commandLine) }
    } else {
        children.associateWith { it.info().arguments().orElse(null)?.toList() }
    }
}

internal fun windowsProcessArguments(commandLine: String?): List<String>? =
    commandLine?.takeIf { it.isNotBlank() }?.let { Shell32Util.CommandLineToArgv(it).drop(1).ifEmpty { null } }

internal fun adapterPid(arguments: Map<Long, List<String>?>, config: Path): Long {
    val unreadable = arguments.filterValues { it == null }.keys
    check(unreadable.isEmpty()) { "Missing command line for daemon children $unreadable" }
    val matches = arguments.filterValues { it == listOf("dap", "--runtime-config", config.toString()) }.keys
    return matches.singleOrNull() ?: error("Expected one live dap child for $config, matched $matches among ${arguments.keys}")
}
