package org.ferretlang.jetbrains.conformance

import com.google.gson.JsonObject

internal fun JsonObject.string(name: String): String? = get(name)?.takeUnless { it.isJsonNull }?.asString
internal fun JsonObject.number(name: String): Int? = get(name)?.takeUnless { it.isJsonNull }?.asInt
internal fun JsonObject.objects(name: String): List<JsonObject> = getAsJsonArray(name)?.map { it.asJsonObject }.orEmpty()
