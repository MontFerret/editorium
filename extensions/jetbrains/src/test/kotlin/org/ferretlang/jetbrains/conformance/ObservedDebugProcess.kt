package org.ferretlang.jetbrains.conformance

import com.google.gson.JsonObject
import java.io.FilterInputStream
import java.io.FilterOutputStream
import java.io.InputStream
import java.io.OutputStream
import java.io.PipedInputStream
import java.io.PipedOutputStream
import java.util.concurrent.CompletableFuture
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread

/** The debugger still owns the real child and its stdin, stdout, exit and destruction. */
internal class ObservedDebugProcess(private val process: Process) : Process() {
    private val messages = Any()
    private val connection = Any()
    private val sent = mutableListOf<JsonObject>()
    private val received = mutableListOf<JsonObject>()
    private val input = PipedInputStream(64 * 1024)
    private val forwarded = PipedOutputStream(input)
    private var forwardedBytes = 0L
    @Volatile private var delivery: Pair<Long, CompletableFuture<Unit>>? = null
    // The next read beyond the held frame establishes that the LSP4J reader
    // has returned from dispatching it, even when its request was cancelled.
    private val observedInput = object : FilterInputStream(input) {
        private var consumed = 0L
        private fun beforeRead() { delivery?.let { (end, done) -> if (consumed >= end) done.complete(Unit) } }
        override fun read(): Int {
            beforeRead()
            return input.read().also { if (it >= 0) consumed++ }
        }
        override fun read(bytes: ByteArray, off: Int, len: Int): Int {
            beforeRead()
            return input.read(bytes, off, len).also { if (it > 0) consumed += it }
        }
    }
    private val decoder = DapFrameReader()
    private var selector: Int? = null
    private var held: ByteArray? = null
    private var waiting: CompletableFuture<JsonObject>? = null
    @Volatile private var failure: Throwable? = null

    private val output = object : FilterOutputStream(process.outputStream) {
        @Synchronized
        override fun write(bytes: ByteArray, offset: Int, length: Int) {
            decoder.accept(bytes, offset, length) { request ->
                synchronized(messages) { record(sent, request) }
            }
            out.write(bytes, offset, length)
        }

        override fun write(value: Int) = write(byteArrayOf(value.toByte()), 0, 1)
    }

    init {
        thread(isDaemon = true, name = "Editorium DAP observation ${process.pid()}") {
            try {
                process.inputStream.buffered().use { source ->
                    while (true) {
                        val (frame, message) = DapFrameReader.read(source) ?: break
                        synchronized(connection) {
                            val reference = selector
                            val request = if (reference != null) requestFor(message) else null
                            val args = request?.getAsJsonObject("arguments")
                            if (message.string("command") == "variables" && message.get("success")?.asBoolean == true &&
                                reference != null && args?.number("variablesReference") == reference &&
                                args.string("filter") == "indexed" && (args.number("start") ?: 0) == 0) {
                                selector = null
                                held = frame
                                waiting?.complete(message)
                            } else {
                                forward(frame, message)
                            }
                        }
                    }
                }
            } catch (error: Exception) {
                if (process.isAlive) failure = error
                waiting?.completeExceptionally(error)
            } finally {
                forwarded.close()
            }
        }
    }

    private fun record(target: MutableList<JsonObject>, message: JsonObject) {
        check(target.size < 2048) { "DAP observation history overflow" }
        target.add(message)
    }

    private fun forward(frame: ByteArray, message: JsonObject) {
        synchronized(messages) { record(received, message) }
        forwardedBytes += frame.size
        forwarded.write(frame)
        forwarded.flush()
    }

    fun requests(): List<JsonObject> = synchronized(messages) {
        failure?.let { throw IllegalStateException("DAP request observation failed", it) }
        sent.toList()
    }

    fun responses(command: String): List<JsonObject> = synchronized(messages) {
        failure?.let { throw IllegalStateException("DAP response observation failed", it) }
        received.filter { it.string("type") == "response" && it.string("command") == command }
    }

    fun requestFor(reply: JsonObject): JsonObject? {
        val seq = reply.number("request_seq") ?: return null
        return synchronized(messages) { sent.firstOrNull { it.number("seq") == seq } }
    }

    fun arm(reference: Int): CompletableFuture<JsonObject> = synchronized(connection) {
        check(selector == null && held == null && waiting == null)
        selector = reference
        CompletableFuture<JsonObject>().also { waiting = it }
    }

    fun release(): CompletableFuture<Unit> = synchronized(connection) {
        val frame = held
        val reply = if (frame == null) null else waiting?.getNow(null)
        selector = null
        held = null
        waiting = null
        if (frame == null) return@synchronized CompletableFuture.completedFuture(Unit)
        val done = CompletableFuture<Unit>()
        delivery = (forwardedBytes + frame.size) to done
        forward(frame, requireNotNull(reply))
        done
    }

    override fun getInputStream(): InputStream = observedInput
    override fun getOutputStream(): OutputStream = output
    override fun getErrorStream(): InputStream = process.errorStream
    override fun waitFor(): Int = process.waitFor()
    override fun waitFor(timeout: Long, unit: TimeUnit): Boolean = process.waitFor(timeout, unit)
    override fun exitValue(): Int = process.exitValue()
    override fun destroy() = process.destroy()
    @Volatile var forced = false
        private set

    override fun destroyForcibly(): Process { forced = true; process.destroyForcibly(); return this }
    override fun isAlive(): Boolean = process.isAlive
    override fun pid(): Long = process.pid()
    override fun toHandle(): ProcessHandle = process.toHandle()
}
