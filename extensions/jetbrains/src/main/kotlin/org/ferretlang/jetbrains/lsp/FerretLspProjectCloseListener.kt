package org.ferretlang.jetbrains.lsp

import com.intellij.openapi.project.Project
import com.intellij.openapi.project.ProjectCloseListener
import com.intellij.platform.lsp.api.LspClientManager

internal class FerretLspProjectCloseListener : ProjectCloseListener {
    override fun projectClosing(project: Project) {
        // The platform's stop callback still needs the project's daemon code analyzer.
        project.getServiceIfCreated(LspClientManager::class.java)
            ?.stopClients(FerretLspIntegrationProvider::class.java)
    }
}
