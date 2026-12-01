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
import javax.swing.JButton
import javax.swing.JComponent
import javax.swing.JTextArea

internal class NativeRuntimeSelection(private val project: Project) : AutoCloseable {
    val configuration = FerretRunConfigurationType.getInstance().configurationFactories.single()
        .createTemplateConfiguration(project) as FerretRunConfiguration
    private val editor = FerretRunConfigurationEditor(project)
    private val combo get() = requireNotNull(UIUtil.findComponentOfType(editor.component, JComboBox::class.java))
    private val choice = Regex("""^.* — (.+) \[([^\]]+)]$""")
    private var controls: FerretRuntimeConfigurable? = null
    private val status get() = UIUtil.findComponentsOfType(editor.component, JTextArea::class.java)
        .single { !it.isEditable }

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

    fun catalog(allowFailure: Boolean = false): Map<String, Any> {
        editor.resetFrom(configuration)
        combo.firePopupMenuWillBecomeVisible()
        PlatformTestUtil.waitWithEventsDispatching("Waiting for catalog in runtime picker", {
            (0 until combo.itemCount).any { choice.matches(combo.getItemAt(it).toString()) } ||
                (allowFailure && status.isVisible && !status.text.startsWith("Loading"))
        }, 15)
        val items = (0 until combo.itemCount).map { combo.getItemAt(it).toString() }
        val default = items.single { it.startsWith("Daemon default") }.substringAfterLast('(', "").removeSuffix(")")
        val saved = items.filter { it.endsWith(" (unresolved)") || it.endsWith(" (unavailable)") }.map {
            mapOf("name" to it.substringBeforeLast(" ("), "description" to it.substringAfterLast('(').removeSuffix(")"))
        }
        return mapOf("default" to default, "saved" to saved, "diagnostic" to status.text, "entries" to items.mapNotNull { choice.matchEntire(it) }.map {
            mapOf("name" to it.groupValues[1], "provider" to it.groupValues[2])
        })
    }

    fun select(name: String): Map<String, String> {
        val entry = (0 until combo.itemCount).map(combo::getItemAt).single {
            if (name.isEmpty()) it.toString().startsWith("Daemon default") else
                choice.matchEntire(it.toString())?.groupValues?.get(1) == name
        }
        combo.selectedItem = entry
        editor.applyTo(configuration)
        return mapOf("name" to configuration.runtimeName)
    }

    fun reload(): Map<String, Any> {
        controls?.disposeUIResources()
        val settings = FerretRuntimeConfigurable(project).also { controls = it }
        val component = settings.createComponent()
        val reload = UIUtil.findComponentsOfType(component, JButton::class.java).single { it.text == "Reload runtimes" }
        val diagnostic = UIUtil.findComponentsOfType(reload.parent.parent as JComponent, JTextArea::class.java).single()
        if (!reload.isEnabled) return mapOf("outcome" to "blocked", "diagnostic" to diagnostic.text, "catalog" to catalog(true))
        reload.doClick(0)
        val catalog = catalog(true)
        return mapOf("outcome" to if (catalog["default"] == "") "failed" else "ready",
            "diagnostic" to catalog.getValue("diagnostic"), "catalog" to catalog)
    }

    override fun close() {
        controls?.disposeUIResources()
        Disposer.dispose(editor)
    }
}
