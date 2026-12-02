package org.ferretlang.jetbrains.conformance

import com.intellij.execution.ExecutionException
import com.intellij.testFramework.LoggedErrorProcessor

internal class NativeLaunchRejection : LoggedErrorProcessor() {
    var cause: ExecutionException? = null
        private set

    override fun processError(
        category: String,
        message: String,
        details: Array<out String>,
        t: Throwable?,
    ): Set<Action> {
        // The headless platform logs the error that would appear in a launch dialog.
        if (t is ExecutionException && category.endsWith("ExecutionUtil") && message.startsWith("Error running ")) {
            cause = t
            return Action.NONE
        }
        return super.processError(category, message, details, t)
    }
}
