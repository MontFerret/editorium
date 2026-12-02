package org.ferretlang.jetbrains.conformance

import com.google.gson.JsonObject
import com.google.gson.JsonParser
import java.io.ByteArrayOutputStream
import java.io.InputStream

internal class DapFrameReader {
    private var bytes = ByteArray(0)

    fun accept(chunk: ByteArray, offset: Int, length: Int, receive: (JsonObject) -> Unit) {
        bytes += chunk.copyOfRange(offset, offset + length)
        check(bytes.size <= maxBody + maxHeader) { "DAP observation frame exceeded its bound" }
        while (true) {
            val headerEnd = (0 until bytes.size - 3).firstOrNull {
                bytes[it] == 13.toByte() && bytes[it + 1] == 10.toByte() && bytes[it + 2] == 13.toByte() && bytes[it + 3] == 10.toByte()
            } ?: return
            val size = contentLength(bytes.copyOfRange(0, headerEnd).decodeToString())
            val end = headerEnd + 4 + size
            if (bytes.size < end) return
            receive(parse(bytes.copyOfRange(headerEnd + 4, end)))
            bytes = bytes.copyOfRange(end, bytes.size)
        }
    }

    companion object {
        private const val maxHeader = 8192
        private const val maxBody = 4 * 1024 * 1024

        fun read(input: InputStream): Pair<ByteArray, JsonObject>? {
            val header = ByteArrayOutputStream()
            var trailing = 0
            while (trailing != 0x0d0a0d0a) {
                val next = input.read()
                if (next == -1 && header.size() == 0) return null
                check(next != -1 && header.size() < maxHeader) { "Incomplete DAP header" }
                header.write(next)
                trailing = (trailing shl 8) or next
            }
            val body = input.readNBytes(contentLength(header.toString(Charsets.US_ASCII)))
            return (header.toByteArray() + body) to parse(body)
        }

        private fun contentLength(header: String): Int {
            val line = header.lineSequence().single { it.startsWith("Content-Length:", ignoreCase = true) }
            return line.substringAfter(':').trim().toInt().also { check(it in 1..maxBody) }
        }

        private fun parse(body: ByteArray): JsonObject = JsonParser.parseString(body.decodeToString()).asJsonObject
    }
}
