package org.ferretlang.jetbrains.conformance

import com.intellij.openapi.application.ApplicationManager
import com.intellij.ui.SimpleTextAttributes
import com.intellij.xdebugger.frame.XCompositeNode
import com.intellij.xdebugger.frame.XDebuggerTreeNodeHyperlink
import com.intellij.xdebugger.frame.XValueChildrenList
import javax.swing.Icon

/** Retains one editor callback page and its native load-more action. */
internal class NativeInspectionNode(private val current: () -> Boolean) : XCompositeNode {
    var rows: XValueChildrenList? = null
        private set
    var last = false
        private set
    var next: Runnable? = null
        private set
    var failure: String? = null
        private set

    override fun isObsolete(): Boolean = !current()

    override fun addChildren(children: XValueChildrenList, last: Boolean) {
        ApplicationManager.getApplication().assertIsDispatchThread()
        check(rows == null && children.size() <= 1000) { "Unexpected or oversized XDebugger child batch" }
        rows = children
        this.last = last
    }

    override fun setErrorMessage(message: String) { failure = message }
    override fun setErrorMessage(message: String, link: XDebuggerTreeNodeHyperlink?) { failure = message }
    @Deprecated("Legacy callback without a continuation")
    override fun tooManyChildren(remaining: Int) = error("No native continuation action")
    override fun tooManyChildren(remaining: Int, addNextChildren: Runnable) { next = addNextChildren }
    override fun setAlreadySorted(alreadySorted: Boolean) = Unit
    override fun setMessage(message: String, icon: Icon?, attributes: SimpleTextAttributes, link: XDebuggerTreeNodeHyperlink?) = Unit

    fun more() {
        val action = requireNotNull(next) { "Native continuation is no longer available" }
        next = null
        failure = null
        rows = null
        last = false
        action.run()
    }
}
