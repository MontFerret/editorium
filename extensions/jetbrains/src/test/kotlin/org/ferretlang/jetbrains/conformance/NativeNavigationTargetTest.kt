package org.ferretlang.jetbrains.conformance

import com.intellij.openapi.fileEditor.FileEditorManager
import com.intellij.openapi.fileEditor.OpenFileDescriptor
import com.intellij.openapi.vfs.LocalFileSystem
import com.intellij.openapi.vfs.newvfs.impl.VfsRootAccess
import com.intellij.testFramework.fixtures.BasePlatformTestCase
import java.nio.file.Files

class NativeNavigationTargetTest : BasePlatformTestCase() {
    fun testReportsSelectedFileWhenNavigationPreservesCaretCoordinates() {
        val files = FileEditorManager.getInstance(project)
        val directory = Files.createTempDirectory("navigation-target-").toRealPath()
        VfsRootAccess.allowRootAccess(testRootDisposable, directory.toString())
        try {
            for (name in listOf("origin.txt", "destination.txt")) {
                val path = directory.resolve(name)
                Files.writeString(path, "same text")
                val file = requireNotNull(LocalFileSystem.getInstance().refreshAndFindFileByNioFile(path))
                val editor = requireNotNull(files.openTextEditor(OpenFileDescriptor(project, file), true))
                editor.caretModel.moveToOffset(4)
                assertEquals(
                    mapOf("path" to file.toNioPath().toString(), "position" to mapOf("line" to 0, "column" to 4)),
                    selectedNavigationTarget(files),
                )
            }
        } finally {
            for (file in files.openFiles.filter { it.parent?.toNioPath() == directory }) files.closeFile(file)
            directory.toFile().deleteRecursively()
        }
    }
}
