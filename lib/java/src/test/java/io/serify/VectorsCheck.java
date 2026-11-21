// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package io.serify;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;

import java.io.File;
import java.io.IOException;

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
            var schema = WorkerLib.parseSchemaFields(v.get("schema"));
            var out = WorkerLib.encodeFieldMap(WorkerLib.decodeFieldMap(v.get("data"), schema), schema, mapper);
            // Re-read through the parser so an IntNode and a LongNode holding
            // the same number compare equal, as their JSON text does.
            boolean ok = mapper.readTree(mapper.writeValueAsString(out)).equals(v.get("data"));
            System.out.println((ok ? "ok   " : "FAIL ") + v.get("name").asText() + " round-trips");
            if (!ok) {
                System.out.println("     got " + mapper.writeValueAsString(out));
                failures++;
            }
        }
        if (failures > 0) {
            System.out.println(failures + " vector(s) failed");
            System.exit(1);
        }
    }
}
