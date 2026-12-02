package org.ferretlang.jetbrains.conformance

import com.google.gson.JsonObject
import com.intellij.execution.executors.DefaultRunExecutor
import com.intellij.execution.impl.ConsoleViewImpl
import com.intellij.execution.process.ProcessEvent
import com.intellij.execution.process.ProcessListener
import com.intellij.execution.runners.ExecutionEnvironmentBuilder
import com.intellij.execution.runners.ProgramRunner
import com.intellij.execution.ui.RunContentDescriptor
import com.intellij.execution.ui.RunContentManager
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.project.Project
import com.intellij.testFramework.LoggedErrorProcessor
import com.intellij.testFramework.PlatformTestUtil
import org.ferretlang.jetbrains.run.FerretRunConfiguration
import org.ferretlang.jetbrains.run.FerretRunConfigurationType
import java.util.concurrent.atomic.AtomicBoolean

internal class NativeExecutionDriver(
    private val project: Project,
    private val documents: NativeLanguageDriver,
    private val emit: (String, String, Any) -> Unit,
    private val selectedRuntime: () -> String = { "" },
) {
    private val executor = DefaultRunExecutor.getRunExecutorInstance()
    private val launches = mutableMapOf<String, RunContentDescriptor?>()
    private var closed = false

    fun dispatch(method: String, params: JsonObject): Any {
        val id = params["id"].asString
        return when (method) {
            "execution.start" -> {
                val source = documents.read(params)
                val admission = source.filterKeys { it in setOf("path", "uri", "revision") }
                ApplicationManager.getApplication().invokeAndWait {
                    check(!closed && !launches.containsKey(id)) { "Duplicate or closed Run $id" }
                    launches[id] = null
                    val configuration = FerretRunConfigurationType.getInstance().configurationFactories.single()
                        .createTemplateConfiguration(project) as FerretRunConfiguration
                    configuration.sourcePath = source.getValue("path").toString()
                    configuration.runtimeName = params["runtime"]?.asString ?: selectedRuntime()
                    configuration.workingDirectory = params["workingDirectory"].asString
                    configuration.parametersJson = params["bindings"].asJsonObject.toString()
                    configuration.setGeneratedName()
                    val environment = ExecutionEnvironmentBuilder.create(executor, configuration).build(object : ProgramRunner.Callback {
                        override fun processStarted(descriptor: RunContentDescriptor) {
                            observe(id, descriptor, admission)
                        }

                        override fun processNotStarted(error: Throwable?) {
                            reject(id, error)
                        }
                    })
                    try {
                        val rejection = NativeLaunchRejection()
                        LoggedErrorProcessor.executeWith<RuntimeException>(rejection) { environment.runner.execute(environment) }
                        rejection.cause?.let { reject(id, it) }
                    } catch (error: com.intellij.execution.ExecutionException) {
                        reject(id, error)
                    } catch (error: Throwable) {
                        if (launches[id] == null) launches.remove(id)
                        throw error
                    }
                }
                mapOf("id" to id)
            }
            "execution.stop" -> {
                ApplicationManager.getApplication().invokeAndWait {
                    val handler = checkNotNull(launches[id]?.processHandler) { "Unknown admitted Run $id" }
                    check(!handler.isProcessTerminating && !handler.isProcessTerminated) { "Run $id already ended" }
                    handler.destroyProcess()
                    check(handler.isProcessTerminating || handler.isProcessTerminated) { "Stop was not dispatched for $id" }
                }
                mapOf("id" to id)
            }
            else -> error("Unknown Run operation: $method")
        }
    }

    private fun reject(id: String, error: Throwable?) {
        if (!launches.containsKey(id)) return
        launches.remove(id)
        emit("execution.terminal", id, mapOf("outcome" to "rejected", "raw" to
            (error?.stackTraceToString() ?: "Native Run was not admitted")))
    }

    private fun observe(id: String, descriptor: RunContentDescriptor, admission: Map<String, Any>) {
        launches[id] = descriptor
        val handler = checkNotNull(descriptor.processHandler)
        if (closed && !handler.isProcessTerminated) handler.destroyProcess()
        val console = descriptor.executionConsole as ConsoleViewImpl
        emit("execution.admitted", id, admission)
        val observed = AtomicBoolean()
        fun terminal() {
            if (observed.compareAndSet(false, true)) {
                ApplicationManager.getApplication().invokeLater {
                    try {
                        console.component
                        console.flushDeferredText()
                        val raw = console.text
                        val runtime = preparation.findAll(raw).singleOrNull()
                        val code = checkNotNull(handler.exitCode)
                        val outcome = when {
                            code == 0 -> "completed"
                            code == 130 -> "cancelled"
                            raw.contains("watch ended before", ignoreCase = true) ||
                                raw.contains("execution watch did not end", ignoreCase = true) ||
                                raw.contains("connection lost", ignoreCase = true) -> "incomplete"
                            else -> "failed"
                        }
                        val result = when (outcome) {
                            "completed" -> renderedPayload(raw, "Ferret execution completed.")
                            "cancelled" -> renderedPayload(raw, "Cancelling Ferret execution...", "Ferret execution cancelled.")
                            else -> {
                                check(raw.lineSequence().none { it == "Ferret execution completed." }) { "Failed Run showed completion: $raw" }
                                ""
                            }
                        }
                        emit("execution.terminal", id, mapOf("outcome" to outcome, "exitCode" to code,
                            "raw" to raw, "resultPresent" to result.isNotEmpty(), "resultText" to result,
                            "runtime" to runtime?.groupValues?.get(1), "provider" to runtime?.groupValues?.get(2)))
                    } catch (error: Throwable) {
                        emit("execution.terminal", id, mapOf("outcome" to "incomplete", "raw" to error.stackTraceToString()))
                    }
                }
            }
        }
        handler.addProcessListener(object : ProcessListener {
            override fun processTerminated(event: ProcessEvent) = terminal()
        })
        if (handler.isProcessTerminated) terminal()
    }

    private fun renderedPayload(raw: String, vararg lifecycleLines: String): String = raw.lineSequence()
        .filterNot { preparation.matches(it) || it in lifecycleLines }
        .joinToString("\n").trim()

    fun close() {
        if (closed) return
        closed = true
        try {
            PlatformTestUtil.waitWithEventsDispatching("Native Run admissions did not settle", { launches.values.none { it == null } }, 6)
        } finally {
            val descriptors = launches.values.filterNotNull()
            val handlers = descriptors.mapNotNull { it.processHandler }
            handlers.filterNot { it.isProcessTerminated || it.isProcessTerminating }.forEach { it.destroyProcess() }
            PlatformTestUtil.waitWithEventsDispatching("Native Runs did not terminate", { handlers.all { it.isProcessTerminated } }, 12)
            val contents = RunContentManager.getInstance(project)
            for (descriptor in descriptors) {
                if (contents.allDescriptors.contains(descriptor)) contents.removeRunContent(executor, descriptor)
            }
            launches.clear()
        }
    }

    companion object {
        val operations = listOf("execution.start", "execution.stop")
        private val preparation = Regex("""^Preparing Ferret runtime '(.*)' \(([^()]+)\)\.$""", RegexOption.MULTILINE)
    }
}
