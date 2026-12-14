// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package io.serify;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;

import java.io.File;
import java.io.IOException;
import java.util.List;
import java.util.NoSuchElementException;

/**
 * Round-trips the vectors every library shares: decoding each wire value and
 * encoding it back must give the value it came from. No test framework, so the
 * library's tests add no dependency. From lib/java:
 *
 * <pre>
 * mvn -q test-compile org.codehaus.mojo:exec-maven-plugin:3.5.0:java \
 *     -Dexec.mainClass=io.serify.VectorsCheck -Dexec.classpathScope=test \
 *     -Dexec.args=../vectors/vectors.json
 * </pre>
 *
 * Exits non-zero if any vector fails.
 */
public final class VectorsCheck {
    public static void main(String[] args) throws IOException {
        if (args.length != 1) {
            throw new IllegalArgumentException("usage: VectorsCheck <path to vectors.json>");
        }
        var mapper = new ObjectMapper();
        int failures = 0;
        for (JsonNode v : mapper.readTree(new File(args[0]))) {
            var schema = WorkerLib.parseSchemaNode(v.get("schema"), "");
            var out = WorkerLib.encodeValue(schema, WorkerLib.decodeValue(schema, v.get("data")), mapper);
            // Re-read through the parser so an IntNode and a LongNode holding
            // the same number compare equal, as their JSON text does.
            boolean ok = mapper.readTree(mapper.writeValueAsString(out)).equals(v.get("data"));
            System.out.println((ok ? "ok   " : "FAIL ") + v.get("name").asText() + " round-trips");
            if (!ok) {
                System.out.println("     got " + mapper.writeValueAsString(out));
                failures++;
            }
        }
        // Each vector's schema is one the library implements, and kinds.json,
        // beside vectors.json, names what it must report missing.
        for (JsonNode v : mapper.readTree(new File(args[0]))) {
            var got = WorkerLib.unsupportedKinds(WorkerLib.parseSchemaNode(v.get("schema"), ""));
            failures += report(got.isEmpty(), v.get("name").asText() + " needs no unsupported kind", got);
        }
        for (JsonNode k : mapper.readTree(new File(new File(args[0]).getParentFile(), "kinds.json"))) {
            var got = WorkerLib.unsupportedKinds(WorkerLib.parseSchemaNode(k.get("schema"), ""));
            var want = new java.util.ArrayList<String>();
            k.get("unsupported").forEach(n -> want.add(n.asText()));
            failures += report(got.equals(want), k.get("name").asText(), got);
        }
        // The vectors of kinds only some libraries implement: each whose kinds
        // this one implements round-trips.
        for (JsonNode v : mapper.readTree(new File(new File(args[0]).getParentFile(), "partial/vectors.json"))) {
            var schema = WorkerLib.parseSchemaNode(v.get("schema"), "");
            var name = v.get("name").asText();
            if (!WorkerLib.unsupportedKinds(schema).isEmpty()) continue;
            WorkerLib.setDefinitions(v.path("definitions"));
            var out = WorkerLib.encodeValue(schema, WorkerLib.decodeValue(schema, v.get("data")), mapper);
            var ok = mapper.readTree(mapper.writeValueAsString(out)).equals(v.get("data"));
            failures += report(ok, name + " (partial) round-trips", out);
        }

        for (String getter : List.of("getU32", "getListU32", "getStruct", "getOptionalString", "getMap")) {
            String message;
            try {
                WorkerLib.FieldMap.class.getMethod(getter, String.class).invoke(new WorkerLib.FieldMap(), "gone");
                message = "returned";
            } catch (java.lang.reflect.InvocationTargetException e) {
                message = e.getCause().getMessage();
            } catch (ReflectiveOperationException e) {
                throw new IllegalStateException(e);
            }
            failures += report("field \"gone\" not found".equals(message),
                    getter + " of a missing field throws, naming it", message);
        }
        var twoFields = WorkerLib.parseSchemaNode(mapper.readTree(
                "{\"type\":\"struct\",\"fields\":[{\"name\":\"a\",\"type\":\"uint32\"},{\"name\":\"b\",\"type\":\"string\"}]}"), "").fields;
        String decodeMessage;
        try {
            WorkerLib.decodeFieldMap(mapper.readTree("{\"a\":5}"), twoFields);
            decodeMessage = "returned";
        } catch (NoSuchElementException e) {
            decodeMessage = e.getMessage();
        }
        failures += report("field \"b\" is missing from the data".equals(decodeMessage),
                "decoding data that lacks a field throws, naming it", decodeMessage);
        String unknownMessage;
        try {
            WorkerLib.decodeFieldMap(mapper.readTree("{\"a\":5,\"b\":\"x\",\"c\":1}"), twoFields);
            unknownMessage = "returned";
        } catch (NoSuchElementException e) {
            unknownMessage = e.getMessage();
        }
        failures += report("field \"c\" is not in the schema".equals(unknownMessage),
                "decoding data with a field not in the schema throws, naming it", unknownMessage);
        var onlyA = new WorkerLib.FieldMap();
        onlyA.setU32("a", 5);
        String encodeMessage;
        try {
            WorkerLib.encodeFieldMap(onlyA, twoFields, mapper);
            encodeMessage = "returned";
        } catch (NoSuchElementException e) {
            encodeMessage = e.getMessage();
        }
        failures += report("field \"b\" is not set".equals(encodeMessage),
                "encoding a FieldMap that lacks a field throws, naming it", encodeMessage);
        var withNone = new WorkerLib.FieldMap();
        withNone.setOptionalString("note", null);
        failures += report(withNone.getOptionalString("note").isEmpty(),
                "an optional getter is empty for a present none", withNone.getOptionalString("note"));

        // Every float16 and bfloat16 pattern but a NaN's survives decoding and
        // rounding back, and 0.1 rounds to the nearest float16.
        int halfMismatches = 0;
        for (int bits = 0; bits < 1 << 16; bits++) {
            float h = WorkerLib.Half.float16Value(bits);
            if (!Float.isNaN(h) && WorkerLib.Half.float16Bits(h) != bits) halfMismatches++;
            float bf = Float.intBitsToFloat(bits << 16);
            if (!Float.isNaN(bf) && WorkerLib.Half.bfloat16Bits(bf) != bits) halfMismatches++;
        }
        failures += report(halfMismatches == 0, "every 16-bit float pattern round-trips", halfMismatches);
        failures += report(WorkerLib.Half.float16Bits(0.1f) == 0x2e66, "0.1 rounds to float16 0x2e66",
                Integer.toHexString(WorkerLib.Half.float16Bits(0.1f)));
        failures += report(WorkerLib.Half.float16Bits(65520f) == 0x7c00, "65520 rounds past the largest float16",
                Integer.toHexString(WorkerLib.Half.float16Bits(65520f)));

        // An option travels as the sum none | some(T) and an enum as {arm: null};
        // the bare forms fail.
        var tagged = WorkerLib.parseSchemaNode(mapper.readTree(
                "{\"type\":\"struct\",\"fields\":[{\"name\":\"o\",\"type\":\"optional<uint64>\"},"
                + "{\"name\":\"e\",\"type\":\"enum<red,green>\"}]}"), "");
        for (var bad : new String[] {
                "{\"o\":\"5\",\"e\":{\"red\":null}}",
                "{\"o\":null,\"e\":{\"red\":null}}",
                "{\"o\":{\"maybe\":\"5\"},\"e\":{\"red\":null}}",
                "{\"o\":{\"none\":null},\"e\":\"red\"}",
                "{\"o\":{\"none\":null},\"e\":{\"blue\":null}}"}) {
            boolean rejected;
            try {
                WorkerLib.decodeValue(tagged, mapper.readTree(bad));
                rejected = false;
            } catch (IllegalArgumentException e) {
                rejected = true;
            }
            failures += report(rejected, "rejects " + bad, "accepted");
        }

        // A sum under test has a sealed interface for its model.
        var shape = WorkerLib.parseSchemaNode(mapper.readTree(
                "{\"type\":\"sum<empty, circle: uint32>\",\"variants\":[{\"name\":\"empty\"},"
                + "{\"name\":\"circle\",\"payload\":{\"name\":\"circle\",\"type\":\"uint32\"}}]}"), "");
        var circle = mapper.readTree("{\"circle\":9}");
        var model = WorkerLib.SerifyModelHelper.fromValue(WorkerLib.decodeValue(shape, circle), Shape.class);
        failures += report(model.equals(new Circle(9)), "a sum under test reaches its sealed model", model);
        var back = WorkerLib.encodeValue(shape, WorkerLib.SerifyModelHelper.toValue(model), mapper);
        failures += report(mapper.readTree(mapper.writeValueAsString(back)).equals(circle),
                "a sealed model goes back out as its variant", back);

        if (failures > 0) {
            System.out.println(failures + " vector(s) failed");
            System.exit(1);
        }
    }

    sealed interface Shape permits Empty, Circle {}
    record Empty() implements Shape {}
    record Circle(int radius) implements Shape {}

    private static int report(boolean ok, String what, Object got) {
        System.out.println((ok ? "ok   " : "FAIL ") + what);
        if (!ok) System.out.println("     got " + got);
        return ok ? 0 : 1;
    }
}
