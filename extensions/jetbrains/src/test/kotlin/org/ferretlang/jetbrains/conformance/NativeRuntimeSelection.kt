package org.ferretlang.jetbrains.conformance

import com.intellij.openapi.project.Project
import com.intellij.openapi.util.Disposer
import com.intellij.testFramework.PlatformTestUtil
import java.nio.file.Path
import com.intellij.openapi.ui.TextFieldWithBrowseButton
import com.intellij.util.ui.UIUtil
import org.ferretlang.jetbrains.run.*
import org.ferretlang.jetbrains.runtime.FerretRuntimeConfigurable
import javax.swing.JComboBox

internal class NativeRuntimeSelection(private val project: Project) : AutoCloseable {
    val configuration = FerretRunConfigurationType.getInstance().configurationFactories.single()
        .createTemplateConfiguration(project) as FerretRunConfiguration
    private val editor = FerretRunConfigurationEditor(project)
    private val combo get() = requireNotNull(UIUtil.findComponentOfType(editor.component, JComboBox::class.java))
    private val choice = Regex("""^.* — (.+) \[([^\]]+)]$""")

    var path: Path? = null
        private set

    fun configure(file: Path) {
        val settings = FerretRuntimeConfigurable(project)
        try {
            val field = requireNotNull(UIUtil.findComponentOfType(settings.createComponent(), TextFieldWithBrowseButton::class.java))
            field.text = file.toString()
            settings.apply()
            path = file
        } finally { settings.disposeUIResources() }
    }

    fun catalog(): Map<String, Any> {
        editor.resetFrom(configuration)
        combo.firePopupMenuWillBecomeVisible()
        PlatformTestUtil.waitWithEventsDispatching("Waiting for catalog in runtime picker", {
            (0 until combo.itemCount).any { choice.matches(combo.getItemAt(it).toString()) }
        }, 15)
        val items = (0 until combo.itemCount).map { combo.getItemAt(it).toString() }
        val default = items.single { it.startsWith("Daemon default") }.substringAfterLast('(').removeSuffix(")")
        return mapOf("default" to default, "entries" to items.mapNotNull { choice.matchEntire(it) }.map {
            mapOf("name" to it.groupValues[1], "provider" to it.groupValues[2])
        })
    }

    fun select(name: String): Map<String, String> {
        val entry = (0 until combo.itemCount).map(combo::getItemAt).single {
            choice.matchEntire(it.toString())?.groupValues?.get(1) == name
        }
        combo.selectedItem = entry
        editor.applyTo(configuration)
        return mapOf("name" to configuration.runtimeName)
    }

    override fun close() = Disposer.dispose(editor)
}
