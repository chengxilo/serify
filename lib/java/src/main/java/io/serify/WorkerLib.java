// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package io.serify;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.*;

import java.io.*;
import java.math.BigInteger;
import java.net.Socket;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.lang.reflect.RecordComponent;
import java.util.*;
import java.util.function.Function;
import java.util.function.Supplier;
import java.util.Objects;

/**
 * WorkerLib — Java implementation of the cross-language serialization test framework.
 */
public final class WorkerLib {

    public static final class FieldMap {
        private final Map<String, Object> fields = new LinkedHashMap<>();

        private Object field(String k) {
            if (!fields.containsKey(k)) throw new NoSuchElementException("field \"" + k + "\" not found");
            return fields.get(k);
        }

        public byte     getU8(String k)  { return (Byte) field(k); }
        public short    getU16(String k) { return (Short) field(k); }
        public int      getU32(String k) { return (Integer) field(k); }
        public long     getU64(String k) { return (Long) field(k); }
        /** uint128/int128: Java has no 128-bit primitive, so both are carried as
         *  BigInteger — a long truncates every value above 2^64. */
        public BigInteger getBig(String k) { return (BigInteger) field(k); }
        public byte     getI8(String k)  { return (Byte) field(k); }
        public short    getI16(String k) { return (Short) field(k); }
        public int      getI32(String k) { return (Integer) field(k); }
        public long     getI64(String k) { return (Long) field(k); }
        public float    getF32(String k) { return (Float) field(k); }
        public double   getF64(String k) { return (Double) field(k); }
        public boolean  getBool(String k) { return (Boolean) field(k); }
        public String   getString(String k) { return (String) field(k); }
        public byte[]   getBytes(String k)  { return (byte[]) field(k); }
        @SuppressWarnings("unchecked")
        public List<String>  getListString(String k) { return (List<String>) field(k); }
        public Optional<String> getOptionalString(String k) {
            return Optional.ofNullable((String) field(k));
        }
        public FieldMap getStruct(String k) { return (FieldMap) field(k); }
        public FieldMap getOptionalStruct(String k) { return (FieldMap) field(k); }
        @SuppressWarnings("unchecked")
        public List<FieldMap> getListStruct(String k) { return (List<FieldMap>) field(k); }
        @SuppressWarnings("unchecked")
        public List<Integer> getListU32(String k) { return (List<Integer>) field(k); }
        @SuppressWarnings("unchecked")
        public List<Long> getListU64(String k) { return (List<Long>) field(k); }
        @SuppressWarnings("unchecked")
        public List<Float> getListF32(String k) { return (List<Float>) field(k); }
        @SuppressWarnings("unchecked")
        public Map<String, Object> getMap(String k) {
            return (Map<String, Object>) field(k);
        }

        public void setU8(String k, byte v)     { fields.put(k, v); }
        public void setU16(String k, short v)   { fields.put(k, v); }
        public void setU32(String k, int v)     { fields.put(k, v); }
        public void setU64(String k, long v)    { fields.put(k, v); }
        public void setBig(String k, BigInteger v) { fields.put(k, v); }
        public void setListBig(String k, List<BigInteger> v) { fields.put(k, v); }
        public void setI8(String k, byte v)     { fields.put(k, v); }
        public void setI16(String k, short v)   { fields.put(k, v); }
        public void setI32(String k, int v)     { fields.put(k, v); }
        public void setI64(String k, long v)    { fields.put(k, v); }
        public void setF32(String k, float v)   { fields.put(k, v); }
        public void setF64(String k, double v)  { fields.put(k, v); }
        public void setBool(String k, boolean v) { fields.put(k, v); }
        public void setString(String k, String v) { fields.put(k, v); }
        public void setBytes(String k, byte[] v)  { fields.put(k, v); }
        public void setListString(String k, List<String> v) { fields.put(k, v); }
        public void setOptionalString(String k, String v)   { fields.put(k, v); }
        public void setStruct(String k, FieldMap v)        { fields.put(k, v); }
        public void setOptionalStruct(String k, FieldMap v) { fields.put(k, v); }
        public void setListStruct(String k, List<FieldMap> v) { fields.put(k, v); }
        public void setListU32(String k, List<Integer> v) { fields.put(k, v); }
        public void setListU64(String k, List<Long> v)    { fields.put(k, v); }
        public void setListF32(String k, List<Float> v)   { fields.put(k, v); }
        public void setMap(String k, Map<String, Object> v) { fields.put(k, v); }

        /** Stores a sum value: the active variant's tag and payload ({@code null} for a unit variant). */
        public void setVariant(String k, String tag, Object v) { fields.put(k, new Variant(tag, v)); }

        /** Returns the sum value stored at {@code k}. */
        public Variant getVariant(String k) {
            var v = field(k);
            if (!(v instanceof Variant variant)) {
                throw new IllegalArgumentException("field \"" + k + "\" is not a variant");
            }
            return variant;
        }

        public Map<String, Object> raw() { return fields; }
    }

    /**
     * One arm of a sum: a tag and its decoded payload ({@code null} for a unit
     * variant). A sum field stores a Variant.
     */
    public static final class Variant {
        public final String tag;
        public final Object value;

        public Variant(String tag, Object value) {
            this.tag   = tag;
            this.value = value;
        }
    }

    /**
     * The present value of an option whose element is itself an option, so that
     * some(none) stays apart from none: an option&lt;option&lt;T&gt;&gt; holds null,
     * {@code new Some(null)} or {@code new Some(x)}. Every other option holds its
     * value bare.
     */
    public record Some(Object value) {}

    // ─────────────────────────────────────────────────────────────────────────
    // Schema
    // ─────────────────────────────────────────────────────────────────────────

    public static final class SchemaField {
        public final String name;
        public final String type;
        public final List<SchemaField> fields;
        public final Map<String, String> tags;
        /** Arms of a sum&lt;...&gt; type; empty for every other type. */
        public final List<SchemaVariant> variants;
        /**
         * The key's own schema, for a map or an omap that travels as [key, value]
         * entries; null otherwise.
         */
        public final SchemaField key;

        public SchemaField(String name, String type, List<SchemaField> fields, Map<String, String> tags) {
            this(name, type, fields, tags, List.of(), null);
        }

        public SchemaField(String name, String type, List<SchemaField> fields, Map<String, String> tags,
                           List<SchemaVariant> variants, SchemaField key) {
            this.name     = name;
            this.type     = type;
            this.fields   = fields   != null ? fields   : List.of();
            this.tags     = tags     != null ? tags     : Map.of();
            this.variants = variants != null ? variants : List.of();
            this.key      = key;
        }

        /** Returns the sum arm named {@code tag}. */
        public SchemaVariant findVariant(String tag) {
            for (var sv : variants) if (sv.name.equals(tag)) return sv;
            throw new IllegalArgumentException("unknown variant \"" + tag + "\"");
        }
    }

    /** One arm of a sum: a tag and its payload schema ({@code null} for a unit variant). */
    public static final class SchemaVariant {
        public final String name;
        public final SchemaField payload;

        public SchemaVariant(String name, SchemaField payload) {
            this.name    = name;
            this.payload = payload;
        }
    }

    static List<SchemaField> parseSchemaFields(JsonNode arr) {
        var result = new ArrayList<SchemaField>();
        for (var f : arr) result.add(parseSchemaNode(f, f.path("name").asText()));
        return result;
    }

    /**
     * Parses one schema node: a named field, or, named "", the type under test.
     * Package-private for VectorsCheck, which runs the shared vectors.
     */
    static SchemaField parseSchemaNode(JsonNode f, String name) {
        if (!f.hasNonNull("type")) throw new IllegalArgumentException("schema node \"" + name + "\" has no type: " + f);
        var type = f.path("type").asText();
        var nested = f.has("fields") ? parseSchemaFields(f.get("fields")) : List.<SchemaField>of();
        var tags = new LinkedHashMap<String, String>();
        if (f.has("tags")) f.get("tags").fields().forEachRemaining(e -> tags.put(e.getKey(), e.getValue().asText()));
        var variants = f.has("variants") ? parseSchemaVariants(f.get("variants")) : List.<SchemaVariant>of();
        var key = f.hasNonNull("key") ? parseSchemaNode(f.get("key"), "") : null;
        return new SchemaField(name, type, nested, tags, variants, key);
    }

    private static List<SchemaVariant> parseSchemaVariants(JsonNode arr) {
        var result = new ArrayList<SchemaVariant>();
        for (var v : arr) {
            var payloadNode = v.get("payload");
            SchemaField payload = null;
            if (payloadNode != null && payloadNode.isObject()) {
                payload = parseSchemaNode(payloadNode, payloadNode.path("name").asText());
            }
            result.add(new SchemaVariant(v.path("name").asText(), payload));
        }
        return result;
    }

    // ─────────────────────────────────────────────────────────────────────────
    // run()
    // ─────────────────────────────────────────────────────────────────────────

    /**
     * The protocol revision this library speaks. The runner requires an exact
     * match and refuses to start a worker reporting anything else.
     */
    private static final int PROTOCOL_VERSION = 3;

    // Audit helpers. They stay private: detectZeroCopy mutates its buffer
    // argument in place with no synchronization, which is safe only because the
    // NDJSON loop that calls it is strictly sequential.

    /**
     * A snapshot of a byte[] field in a FieldMap, used for zero-copy detection.
     *
     * @param fm   the FieldMap containing the field
     * @param key  the field key
     * @param orig a clone of the original value: a {@code byte[]}, or a {@link Variant} whose payload is one
     */
    private record ByteSnap(FieldMap fm, String key, Object orig) {}

    /**
     * Recursively walks a FieldMap and collects snapshots of every byte[] value.
     *
     * @param fm    the FieldMap to walk
     * @param snaps the list to which ByteSnap entries are appended
     */
    private static void collectByteSnaps(FieldMap fm, List<ByteSnap> snaps) {
        var keys = new ArrayList<>(fm.raw().keySet());
        Collections.sort(keys);
        for (var key : keys) {
            var v = fm.raw().get(key);
            if (v instanceof byte[] bytes) {
                snaps.add(new ByteSnap(fm, key, bytes.clone()));
            } else if (v instanceof FieldMap nested) {
                collectByteSnaps(nested, snaps);
            } else if (v instanceof List<?> list) {
                for (var item : list) {
                    if (item instanceof FieldMap nested) collectByteSnaps(nested, snaps);
                }
            } else if (v instanceof Map<?, ?> map) {
                for (var item : map.values()) {
                    if (item instanceof FieldMap nested) collectByteSnaps(nested, snaps);
                }
            } else if (v instanceof Variant variant) {
                // The variant itself cannot alias, but its payload can: snapshot the
                // whole field so a zero-copy payload shows up as a change.
                if (variant.value instanceof byte[] payload) {
                    snaps.add(new ByteSnap(fm, key, new Variant(variant.tag, payload.clone())));
                } else if (variant.value instanceof FieldMap payloadFm) {
                    collectByteSnaps(payloadFm, snaps);
                }
            }
        }
    }

    /**
     * Compares two ObjectNodes and returns the field keys whose values differ.
     *
     * @param before the state before an operation
     * @param after  the state after an operation
     * @return the list of keys with differing values
     */
    private static List<String> dictDiffs(ObjectNode before, ObjectNode after) {
        var diffs = new ArrayList<String>();
        var allKeys = new TreeSet<String>();
        before.fieldNames().forEachRemaining(allKeys::add);
        after.fieldNames().forEachRemaining(allKeys::add);
        for (var k : allKeys) {
            var bv = before.has(k) ? before.get(k) : null;
            var av = after.has(k) ? after.get(k) : null;
            if (!Objects.equals(bv, av)) diffs.add(k);
        }
        return diffs;
    }

    /**
     * Detects whether any byte[] fields in the FieldMap alias the input buffer by XOR-flipping the buffer
     * and checking for changes, then restoring the original values.
     *
     * @param fm  the FieldMap to inspect
     * @param buf the input buffer (will be temporarily XOR-flipped and restored)
     * @return the list of field keys that alias the input buffer
     */
    /**
     * A deep copy of a FieldMap, arrays included. A model hands its byte[] fields
     * to its FieldMap as the same arrays, so a baseline that kept them would
     * change with the model and hide an in-place edit.
     */
    static FieldMap snapshot(FieldMap fm) {
        var out = new FieldMap();
        for (var e : fm.fields.entrySet()) out.fields.put(e.getKey(), snapshotValue(e.getValue()));
        return out;
    }

    private static Object snapshotValue(Object v) {
        if (v instanceof FieldMap f) return snapshot(f);
        if (v instanceof Variant var) return new Variant(var.tag, snapshotValue(var.value));
        if (v instanceof Some some) return new Some(snapshotValue(some.value()));
        if (v instanceof List<?> l) {
            var out = new ArrayList<Object>(l.size());
            for (var x : l) out.add(snapshotValue(x));
            return out;
        }
        if (v instanceof Map<?, ?> m) {
            var out = new LinkedHashMap<Object, Object>();
            for (var e : m.entrySet()) out.put(e.getKey(), snapshotValue(e.getValue()));
            return out;
        }
        if (v != null && v.getClass().isArray()) {
            int n = java.lang.reflect.Array.getLength(v);
            var out = java.lang.reflect.Array.newInstance(v.getClass().getComponentType(), n);
            for (int i = 0; i < n; i++) java.lang.reflect.Array.set(out, i, snapshotValue(java.lang.reflect.Array.get(v, i)));
            return out;
        }
        return v;
    }

    /**
     * Names, in a finding, a value under test that is not a record: with no
     * fields to name, the finding is about the whole value.
     */
    private static final String ROOT_FINDING = "(root)";

    /**
     * The encoded value under test as the object the audit diffs: a record's
     * fields, or any other value as a single entry.
     */
    private static ObjectNode auditView(SchemaField schema, Object root, ObjectMapper mapper) {
        var enc = encodeValue(schema, root, mapper);
        if (schema.type.equals("struct")) return (ObjectNode) enc;
        var view = mapper.createObjectNode();
        view.set(ROOT_FINDING, enc);
        return view;
    }

    /** detectZeroCopy for any value under test. */
    private static List<String> detectRootZeroCopy(Object root, byte[] buf) {
        if (root instanceof FieldMap fm) return detectZeroCopy(fm, buf);
        var view = new FieldMap();
        view.raw().put(ROOT_FINDING, root);
        return detectZeroCopy(view, buf);
    }

    private static List<String> detectZeroCopy(FieldMap fm, byte[] buf) {
        if (buf.length == 0) return List.of();

        var snaps = new ArrayList<ByteSnap>();
        collectByteSnaps(fm, snaps);

        for (int i = 0; i < buf.length; i++) buf[i] ^= 0xFF;

        var aliased = new ArrayList<String>();
        for (var snap : snaps) {
            var cur = snap.fm.raw().get(snap.key);
            if (snap.orig instanceof byte[] orig) {
                if (cur instanceof byte[] curBytes && !Arrays.equals(curBytes, orig)) aliased.add(snap.key);
            } else if (snap.orig instanceof Variant orig
                    && cur instanceof Variant curVariant
                    && orig.value instanceof byte[] origPayload
                    && curVariant.value instanceof byte[] curPayload
                    && !Arrays.equals(curPayload, origPayload)) {
                aliased.add(snap.key);
            }
        }

        for (var snap : snaps) snap.fm.raw().put(snap.key, snap.orig);

        return aliased;
    }

    /**
     * One (serialize, deserialize) pair for a single format, taking and returning
     * the value under test itself: a FieldMap for a record, through the
     * constructors, or, through {@link #of}, a Variant for a sum or the arm's
     * name (a String) for an enum.
     */
    public static final class FormatPair {
        private final Function<Object, byte[]> serialize;
        private final Function<byte[], Object> deserialize;
        private final ModelAuditHook modelAudit;

        private FormatPair(Function<Object, byte[]> serialize, Function<byte[], Object> deserialize,
                           ModelAuditHook modelAudit) {
            this.serialize = serialize;
            this.deserialize = deserialize;
            this.modelAudit = modelAudit;
        }

        public FormatPair(Function<FieldMap, byte[]> serialize) {
            this(serialize, null);
        }

        public FormatPair(Function<FieldMap, byte[]> serialize,
                          Function<byte[], FieldMap> deserialize) {
            this(taking(FieldMap.class, serialize), deserialize == null ? null : deserialize::apply, null);
        }

        /** A pair whose functions take and return a value of {@code type}. */
        public static <V> FormatPair of(Class<V> type, Function<V, byte[]> serialize,
                                        Function<byte[], V> deserialize) {
            return new FormatPair(taking(type, serialize), deserialize == null ? null : deserialize::apply, null);
        }

        private static <V> Function<Object, byte[]> taking(Class<V> type, Function<V, byte[]> f) {
            if (f == null) return null;
            return value -> {
                if (!type.isInstance(value)) {
                    throw new IllegalArgumentException("the serializer takes a " + type.getSimpleName()
                            + ", but the value under test is a " + value.getClass().getSimpleName());
                }
                return f.apply(type.cast(value));
            };
        }

        public Function<Object, byte[]> serialize() { return serialize; }
        public Function<byte[], Object> deserialize() { return deserialize; }
        public ModelAuditHook modelAudit() { return modelAudit; }
    }

    /**
     * Lets {@code --audit} read the model a call actually used, rather than the
     * caller's FieldMap the worker never touched.
     *
     * <p>No deserialize counterpart: a Java String or array cannot view part of
     * another buffer, so a model can never alias the input.
     */
    public static final class ModelAuditHook {
        /** The model's state on entry — the mutation check's baseline. */
        volatile Object before;
        volatile Object live;

        public Object auditBefore() { return before; }

        /** The model's current state, or null before the first call. */
        public Object auditProbe() {
            var m = live;
            return m == null ? null : SerifyModelHelper.toValue(m);
        }
    }

    /** One format of a type registered with a model: the functions speak {@code M}. */
    public record ModelFormatPair<M>(Function<M, byte[]> serialize,
                                     Function<byte[], M> deserialize) {
        public ModelFormatPair(Function<M, byte[]> serialize) {
            this(serialize, null);
        }
    }

    /**
     * One registered type: it answers a format name with the FieldMap-level pair
     * the run loop calls, or null if it does not implement that format.
     *
     * <p>{@link #model} carries a model class, and the format functions then take
     * and return that class — the FieldMap never reaches the worker:
     *
     * <pre>{@code
     * "ledger", TypeEntry.model(LedgerEntry.class,
     *     Map.of("binary", new ModelFormatPair<>(LedgerEntry::marshal, LedgerEntry::unmarshal)))
     * }</pre>
     *
     * <p>A sum under test has a sealed interface for its model.
     *
     * <p>{@link #formats} is the other path, for a type with no natural class
     * (the audit fixtures mutate a FieldMap on purpose).
     *
     * <p>Which of the two a worker wrote is settled by the compiler: an
     * unresolved (type, format) is reported SKIPPED, so a lookup understanding
     * neither spelling would produce a green run made entirely of SKIPs.
     */
    @FunctionalInterface
    public interface TypeEntry {
        /** null means this type does not implement {@code format}. */
        FormatPair resolve(String format);

        /** The model-less path: the functions take and return the value under test itself. */
        static TypeEntry formats(Map<String, FormatPair> formats) {
            return formats::get;
        }

        /**
         * A model, and the formats whose functions speak it. serify converts
         * FieldMap &lt;-&gt; model on the way in and out, using the
         * {@code @SerifyModel}/{@code @SerifyField} binding on {@code model}.
         */
        static <M> TypeEntry model(Class<M> model, Map<String, ModelFormatPair<M>> formats) {
            return format -> {
                var pair = formats.get(format);
                if (pair == null) return null;
                var ser   = pair.serialize();
                var deser = pair.deserialize();

                var hook = new ModelAuditHook();

                return new FormatPair(
                        ser == null ? null
                                : value -> {
                                    var m = SerifyModelHelper.fromValue(value, model);
                                    hook.before = snapshotValue(SerifyModelHelper.toValue(m));
                                    var out = ser.apply(m);
                                    hook.live = m;
                                    return out;
                                },
                        deser == null ? null
                                : data -> SerifyModelHelper.toValue(deser.apply(data)),
                        hook);
            };
        }
    }

    /** Single-type worker: handles whatever type/format the runner asks for. */
    public static void run(
            Function<FieldMap, byte[]> serialize,
            Function<byte[], FieldMap> deserialize) {
        runLoop((t, f) -> new FormatPair(serialize, deserialize));
    }

    /**
     * Look one (type, format) up. null means the worker does not implement it,
     * which the run loop reports to the runner as SKIPPED.
     */
    public static FormatPair resolveRegistered(
            Map<String, TypeEntry> suite, String typeName, String formatName) {
        var entry = suite.get(typeName);
        return entry == null ? null : entry.resolve(formatName);
    }

    /**
     * Multi-type worker. `suite` maps a type name to a {@link TypeEntry} — either
     * {@code TypeEntry.model} or {@code TypeEntry.formats}. A (type, format) that
     * is not registered is reported to the runner as SKIPPED rather than failing
     * the run.
     */
    public static void runSuite(Map<String, TypeEntry> suite) {
        runLoop((t, f) -> resolveRegistered(suite, t, f));
    }

    private static final String ADDR_ENV = "SERIFY_ADDR";
    private static final String TOKEN_ENV = "SERIFY_TOKEN";

    /**
     * Connects to the runner and sends it the token: the protocol has a stream
     * of its own because anything the worker prints to stdout would corrupt it
     * there.
     */
    private static Socket connectToRunner() throws IOException {
        String addr = System.getenv(ADDR_ENV);
        String token = System.getenv(TOKEN_ENV);
        if (addr == null || addr.isEmpty() || token == null || token.isEmpty()) {
            throw new IllegalStateException(ADDR_ENV + " and " + TOKEN_ENV
                + " are not set: a worker runs under the serify runner, which sets them");
        }
        int sep = addr.lastIndexOf(':');
        var socket = new Socket(addr.substring(0, sep), Integer.parseInt(addr.substring(sep + 1)));
        // One small message per round trip: Nagle's algorithm would hold each
        // behind the ACK of the last.
        socket.setTcpNoDelay(true);
        OutputStream w = socket.getOutputStream();
        w.write((token + "\n").getBytes(java.nio.charset.StandardCharsets.UTF_8));
        w.flush();
        return socket;
    }

    private static void runLoop(
            java.util.function.BiFunction<String, String, FormatPair> resolve) {

        Function<Object, byte[]> serialize = null;
        Function<byte[], Object> deserialize = null;
        ModelAuditHook modelAudit = null;

        var mapper = new ObjectMapper();
        SchemaField schema = null;
        boolean auditEnabled = false;

        try (var runner = connectToRunner();
             var br = new BufferedReader(new InputStreamReader(runner.getInputStream(), java.nio.charset.StandardCharsets.UTF_8))) {
            var out = new PrintStream(new BufferedOutputStream(runner.getOutputStream()), false, java.nio.charset.StandardCharsets.UTF_8);
            String line;
            while ((line = br.readLine()) != null) {
                line = line.strip();
                if (line.isEmpty()) continue;

                JsonNode msg = mapper.readTree(line);
                String op    = msg.path("op").asText("");
                String id    = msg.path("id").asText("");

                switch (op) {
                    case "ping" -> {
                        var resp = mapper.createObjectNode();
                        resp.put("op", "ping");
                        resp.put("status", "OK");
                        resp.put("protocol_version", PROTOCOL_VERSION);
                        resp.putObject("domains");
                        out.println(mapper.writeValueAsString(resp));
                        out.flush();
                    }
                    case "bind" -> {
                        schema = parseSchemaNode(msg.path("schema"), "");
                        setDefinitions(msg.path("definitions"));
                        auditEnabled = msg.path("audit").asBoolean(false);
                        var pair = resolve.apply(msg.path("type").asText(""), msg.path("format").asText(""));
                        var resp = mapper.createObjectNode();
                        resp.put("op", "bind");
                        var kinds = pair == null ? List.<String>of() : unsupportedKinds(schema);
                        if (pair == null || !kinds.isEmpty()) {
                            serialize = null;
                            deserialize = null;
                            modelAudit = null;
                            if (pair == null) {
                                resp.put("status", "SKIPPED");
                            } else {
                                resp.put("status", "UNSUPPORTED");
                                var arr = resp.putArray("kinds");
                                kinds.forEach(arr::add);
                            }
                        } else {
                            serialize = pair.serialize();
                            deserialize = pair.deserialize();
                            modelAudit = pair.modelAudit();
                            resp.put("status", "OK");
                        }
                        out.println(mapper.writeValueAsString(resp));
                        out.flush();
                    }
                    case "serialize" -> {
                        try {
                            if (serialize == null) {
                                var r = mapper.createObjectNode();
                                r.put("id", id);
                                r.put("op", "serialize");
                                if (deserialize != null) {
                                    r.put("status", "SKIPPED");
                                    r.put("reason", "direction not registered");
                                } else {
                                    r.put("status", "ERROR");
                                    r.put("error", "no serializer configured (call bind first)");
                                }
                                out.println(mapper.writeValueAsString(r));
                                out.flush();
                                break;
                            }
                            var fm  = decodeValue(schema, msg.path("data"));

                            ObjectNode before = auditEnabled ? auditView(schema, fm, mapper) : null;

                            byte[] outputBytes = serialize.apply(fm);
                            var hex = bytesToHex(outputBytes);

                            var r = mapper.createObjectNode();
                            r.put("id", id); r.put("op", "serialize");
                            r.put("status", "OK"); r.put("hex", hex);

                            if (auditEnabled && before != null) {
                                var audit = mapper.createObjectNode();

                                // Mutation. On a model format the live state is
                                // the model, not the caller's FieldMap.
                                var baseline = before;
                                // The live state: the model on a model format,
                                // the caller's FieldMap otherwise. Both probes
                                // below read it through this, so neither can go
                                // blind on the model path.
                                final var liveAudit = modelAudit;
                                final var liveFm = fm;
                                final var liveSchema = schema;
                                Supplier<ObjectNode> current = () -> {
                                    var live = liveAudit == null ? null : liveAudit.auditProbe();
                                    return auditView(liveSchema, live != null ? live : liveFm, mapper);
                                };

                                if (modelAudit != null) {
                                    var mb = modelAudit.auditBefore();
                                    if (mb != null) baseline = auditView(schema, mb, mapper);
                                }
                                var after = current.get();
                                var diffs = dictDiffs(baseline, after);
                                if (!diffs.isEmpty()) audit.set("mutations", mapper.valueToTree(diffs));

                                // Output zero-copy: does the returned buffer
                                // alias the model's memory?
                                if (outputBytes.length > 0) {
                                    for (int i = 0; i < outputBytes.length; i++) outputBytes[i] ^= 0xFF;
                                    var afterFlip = current.get();
                                    for (int i = 0; i < outputBytes.length; i++) outputBytes[i] ^= 0xFF; // restore
                                    var ozc = dictDiffs(after, afterFlip);
                                    if (!ozc.isEmpty()) audit.set("output_zero_copy_fields", mapper.valueToTree(ozc));
                                }

                                // Stability: serialize again, compare output.
                                byte[] b2 = null;
                                try {
                                    b2 = serialize.apply(fm);
                                } catch (Exception e) {
                                    audit.put("stable", false);
                                    audit.put("stable_error", e.toString());
                                }
                                if (b2 != null && !hex.equals(bytesToHex(b2)))
                                    audit.put("stable", false);

                                if (!audit.isEmpty()) r.set("audit", audit);
                            }

                            out.println(mapper.writeValueAsString(r));
                        } catch (Exception e) {
                            emitError(out, mapper, id, "serialize", "ERROR", e.toString());
                        }
                        out.flush();
                    }
                    case "deserialize" -> {
                        try {
                            if (deserialize == null) {
                                var r = mapper.createObjectNode();
                                r.put("id", id);
                                r.put("op", "deserialize");
                                if (serialize != null) {
                                    r.put("status", "SKIPPED");
                                    r.put("reason", "direction not registered");
                                } else {
                                    r.put("status", "ERROR");
                                    r.put("error", "no deserializer configured (call bind first)");
                                }
                                out.println(mapper.writeValueAsString(r));
                                out.flush();
                                break;
                            }
                            var bytes = hexToBytes(msg.path("hex").asText());
                            byte[] bufSnapshot = auditEnabled ? bytes.clone() : null;

                            var fm = deserialize.apply(bytes);

                            var r = mapper.createObjectNode();
                            r.put("id", id); r.put("op", "deserialize");
                            r.put("status", "OK"); r.set("data", encodeValue(schema, fm, mapper));

                            if (auditEnabled && bufSnapshot != null) {
                                var audit = mapper.createObjectNode();

                                // Deserialize stability: re-deserialize from a fresh clone.
                                Object fm2 = null;
                                try {
                                    fm2 = deserialize.apply(bufSnapshot.clone());
                                } catch (Exception e) {
                                    audit.put("deser_stable", false);
                                    audit.put("deser_stable_error", e.toString());
                                }
                                if (fm2 != null && !dictDiffs(auditView(schema, fm, mapper),
                                        auditView(schema, fm2, mapper)).isEmpty())
                                    audit.put("deser_stable", false);

                                // Input-buffer mutation
                                if (!Arrays.equals(bufSnapshot, bytes))
                                    audit.put("input_mutated", true);

                                // Zero-copy: XOR-flip buffer, check FieldMap, restore.
                                var zc = detectRootZeroCopy(fm, bytes);
                                if (!zc.isEmpty()) audit.set("zero_copy_fields", mapper.valueToTree(zc));

                                if (!audit.isEmpty()) r.set("audit", audit);
                            }

                            out.println(mapper.writeValueAsString(r));
                        } catch (Exception e) {
                            emitError(out, mapper, id, "deserialize", "ERROR", e.toString());
                        }
                        out.flush();
                    }
                    case "exit" -> System.exit(0);
                    default -> {
                        emitError(out, mapper, id, op, "ERROR", "unknown op \"" + op + "\"");
                        out.flush();
                    }
                }
            }
        } catch (IOException e) {
            throw new UncheckedIOException(e);
        }
    }

    // ─────────────────────────────────────────────────────────────────────────
    // Decode
    // ─────────────────────────────────────────────────────────────────────────

    /** The one-key object a sum, an option or an enum travels as. */
    private static Map.Entry<String, JsonNode> singleTag(JsonNode el) {
        if (!el.isObject() || el.size() != 1)
            throw new IllegalArgumentException("expected a one-key object, got " + el);
        return el.fields().next();
    }

    /**
     * Decodes the "data" of a request, a value of the type under test: a
     * FieldMap for a record, a Variant for a sum, the arm's name for an enum.
     */
    public static Object decodeValue(SchemaField root, JsonNode data) {
        var tmp = new FieldMap();
        decodeField(tmp, root, data);
        return tmp.raw().get(root.name);
    }

    /** The inverse of {@link #decodeValue}. */
    public static JsonNode encodeValue(SchemaField root, Object v, ObjectMapper mapper) {
        return encodeField(root, v, mapper);
    }

    public static FieldMap decodeFieldMap(JsonNode data, List<SchemaField> schema) {
        var fm = new FieldMap();
        for (var sf : schema) {
            var el = data.get(sf.name);
            if (el == null || el.isMissingNode()) continue;
            decodeField(fm, sf, el);
        }
        return fm;
    }

    /**
     * What each ref&lt;Name&gt; in the bound schema stands for, from the bind
     * message's definitions. The worker loop binds one schema at a time, so
     * only the bound schema's definitions are ever in use.
     */
    private static Map<String, SchemaField> definitions = Map.of();

    /** Makes defs, a bind message's definitions object, what refs resolve against. */
    static void setDefinitions(JsonNode defs) {
        var parsed = new LinkedHashMap<String, SchemaField>();
        defs.fields().forEachRemaining(e -> parsed.put(e.getKey(), parseSchemaNode(e.getValue(), "")));
        definitions = parsed;
    }

    /** A node whose type is ref&lt;Name&gt; stands for the definition Name, under its own name. */
    private static SchemaField resolveRef(SchemaField sf) {
        if (!sf.type.startsWith("ref<")) return sf;
        var def = definitions.get(sf.type.substring(4, sf.type.length() - 1));
        if (def == null)
            throw new IllegalArgumentException(sf.type + " refers to a definition the bind message does not hold");
        return new SchemaField(sf.name, def.type, def.fields, def.tags, def.variants, def.key);
    }

    private static void decodeField(FieldMap fm, SchemaField node, JsonNode el) {
        var sf = resolveRef(node);
        var name = sf.name;
        var type = sf.type;
        switch (type) {
            case "uint8"  -> fm.setU8(name, (byte) el.intValue());
            case "uint16" -> fm.setU16(name, (short) el.intValue());
            case "uint32" -> fm.setU32(name, el.intValue());
            case "uint64" -> fm.setU64(name, Long.parseUnsignedLong(el.asText()));
            case "uint128", "int128" -> fm.setBig(name, new BigInteger(el.asText()));
            case "int8"  -> fm.setI8(name, (byte) el.intValue());
            case "int16" -> fm.setI16(name, (short) el.intValue());
            case "int32" -> fm.setI32(name, el.intValue());
            case "int64" -> fm.setI64(name, Long.parseLong(el.asText()));
            case "float32" -> {
                byte[] b = hexToBytes(el.asText());
                fm.setF32(name, ByteBuffer.wrap(b).order(ByteOrder.LITTLE_ENDIAN).getFloat());
            }
            case "float64" -> {
                byte[] b = hexToBytes(el.asText());
                fm.setF64(name, ByteBuffer.wrap(b).order(ByteOrder.LITTLE_ENDIAN).getDouble());
            }
            // float16 and bfloat16 are held as the Float that holds every value
            // of either exactly.
            case "float16" -> fm.setF32(name, Half.float16Value(halfBits(el)));
            case "bfloat16" -> fm.setF32(name, Float.intBitsToFloat(halfBits(el) << 16));
            case "bool"   -> fm.setBool(name, el.booleanValue());
            case "string" -> fm.setString(name, el.asText());
            case "bytes"  -> fm.setBytes(name, hexToBytes(el.asText()));
            // int: a decimal string of any size, held as the BigInteger a
            // uint128 is.
            case "int" -> {
                var text = el.asText();
                if (!el.isTextual() || !text.matches("-?[0-9]+"))
                    throw new IllegalArgumentException("int must be a decimal string, got " + el);
                fm.setBig(name, new BigInteger(text));
            }
            // bits: a string of 0 and 1, held as the List<Boolean> a list<bool> is.
            case "bits" -> {
                var text = el.asText();
                if (!el.isTextual() || !text.matches("[01]*"))
                    throw new IllegalArgumentException("bits must be a string of 0 and 1, got " + el);
                var bits = new ArrayList<Object>(text.length());
                for (var c : text.toCharArray()) bits.add(c == '1');
                fm.raw().put(name, bits);
            }
            case "struct" -> fm.setStruct(name, decodeFieldMap(el, sf.fields));
            default -> {
                if (type.startsWith("list<"))    { decodeList(fm, sf, type.substring(5, type.length()-1), el); }
                // Held as the list it travels as; the order is the runner's to ignore.
                else if (type.startsWith("set<") || type.startsWith("bag<")) {
                    decodeList(fm, sf, type.substring(4, type.length() - 1), el);
                }
                else if (sf.key != null) { fm.raw().put(name, decodeEntries(sf, el)); }
                else if (type.startsWith("optional<")) { decodeOptional(fm, sf, type.substring(9, type.length()-1), el); }
                else if (type.startsWith("array<")) {
                    // An array<T,N> is a list whose length the schema fixes, so it
                    // shares decodeList outright and adds only the length check.
                    var parts = splitArrayType(type);
                    decodeList(fm, sf, parts.elem(), el);
                    int got = ((List<?>) fm.raw().get(name)).size();
                    if (got != parts.len())
                        throw new IllegalArgumentException(
                            "array " + name + ": expected " + parts.len() + " elements, got " + got);
                }
                // enum<a,b,c>: {arm: null}, like a sum's unit arm, held as the
                // arm's name.
                else if (type.startsWith("enum<")) {
                    var arm = singleTag(el);
                    if (!arm.getValue().isNull())
                        throw new IllegalArgumentException("enum arm \"" + arm.getKey() + "\" carries " + arm.getValue() + ", not null");
                    var arms = Arrays.stream(type.substring(5, type.length() - 1).split(",")).map(String::trim).toList();
                    if (!arms.contains(arm.getKey()))
                        throw new IllegalArgumentException("\"" + arm.getKey() + "\" is not an arm of " + type);
                    fm.setString(name, arm.getKey());
                }
                else if (type.startsWith("sum<")) { decodeSum(fm, sf, el); }
                else if (type.startsWith("map<")) {
                    var parts = splitMapTypes(type);
                    fm.setMap(name, decodeMap(parts[1], sf.fields, el));
                }
                // Falling off the chain would leave the field absent from the
                // FieldMap, surfacing far downstream as a missing value.
                else throw new IllegalArgumentException("unknown type \"" + type + "\"");
            }
        }
    }

    /**
     * Decodes a sum wire value {tag: payload} (payload null for a unit variant)
     * into a Variant, decoding the payload per the variant's own schema.
     */
    private static void decodeSum(FieldMap fm, SchemaField sf, JsonNode el) {
        var entry = singleTag(el);
        var sv = sf.findVariant(entry.getKey());
        if (sv.payload == null) {
            if (!entry.getValue().isNull())
                throw new IllegalArgumentException("variant \"" + entry.getKey() + "\" carries nothing, got " + entry.getValue());
            fm.setVariant(sf.name, entry.getKey(), null);
            return;
        }
        var tmp = new FieldMap();
        decodeField(tmp, sv.payload, entry.getValue());
        fm.setVariant(sf.name, entry.getKey(), tmp.raw().get(sv.payload.name));
    }

    /** The element type and length of an array&lt;T,N&gt;. */
    private record ArrayType(String elem, int len) {}

    /** Split "array&lt;T,N&gt;" into its element type and length. */
    private static ArrayType splitArrayType(String type) {
        var inner = type.substring(6, type.length() - 1);
        int comma = inner.lastIndexOf(',');
        return new ArrayType(inner.substring(0, comma).trim(),
                             Integer.parseInt(inner.substring(comma + 1).trim()));
    }

    /** Element types a list may carry: every scalar, plus a nested struct. */
    private static final Set<String> LIST_ELEMS = Set.of(
        "uint8", "uint16", "uint32", "uint64", "uint128",
        "int8", "int16", "int32", "int64", "int128",
        "float32", "float64", "bool", "string", "bytes", "int", "bits", "float16", "bfloat16",
        "struct");

    /**
     * Decodes every element through {@link #decodeField}, so a list supports
     * exactly the element types a bare field does.
     */
    private static void decodeList(FieldMap fm, SchemaField listSf, String elemType, JsonNode el) {
        var resolved = resolveRef(new SchemaField(listSf.name, elemType, listSf.fields, listSf.tags));
        var elem = resolved.type;
        var sf = new SchemaField(listSf.name, listSf.type, resolved.fields, listSf.tags);
        if (!LIST_ELEMS.contains(elem))
            throw new IllegalArgumentException("unsupported list element type \"" + elem + "\"");
        if (elem.equals("struct")) {
            var list = new ArrayList<FieldMap>();
            el.forEach(x -> list.add(decodeFieldMap(x, sf.fields)));
            fm.setListStruct(sf.name, list);
            return;
        }
        var elemSf = new SchemaField("e", elem, sf.fields, sf.tags);
        var out = new ArrayList<Object>();
        el.forEach(item -> {
            var tmp = new FieldMap();
            decodeField(tmp, elemSf, item);
            out.add(tmp.raw().get("e"));
        });
        fm.raw().put(sf.name, out);
    }

    private static void decodeOptional(FieldMap fm, SchemaField sf, String elem, JsonNode tagged) {
        var option = singleTag(tagged);
        var el = option.getValue();
        if (!option.getKey().equals("none") && !option.getKey().equals("some"))
            throw new IllegalArgumentException("an option is none or some, not \"" + option.getKey() + "\"");
        if (option.getKey().equals("none")) {
            if (!el.isNull()) throw new IllegalArgumentException("option none carries " + el + ", not null");
            switch (elem) {
                case "string" -> fm.setOptionalString(sf.name, null);
                case "struct" -> fm.setOptionalStruct(sf.name, null);
                default -> fm.raw().put(sf.name, null);
            }
            return;
        }
        if (elem.startsWith("optional<")) {
            var tmp = new FieldMap();
            decodeField(tmp, new SchemaField(sf.name, elem, sf.fields, sf.tags), el);
            fm.raw().put(sf.name, new Some(tmp.raw().get(sf.name)));
            return;
        }
        switch (elem) {
            case "string" -> fm.setOptionalString(sf.name, el.asText());
            case "struct" -> fm.setOptionalStruct(sf.name, decodeFieldMap(el, sf.fields));
            default -> {
                var inner = new SchemaField(sf.name, elem, sf.fields, sf.tags);
                var tmp = new FieldMap();
                decodeField(tmp, inner, el);
                var v = tmp.raw().get(sf.name);
                if (v != null) fm.raw().put(sf.name, v);
            }
        }
    }

    // ─────────────────────────────────────────────────────────────────────────
    // Kinds
    // ─────────────────────────────────────────────────────────────────────────

    /** Every kind this library implements: the names a schema type string starts with. */
    private static final Set<String> KINDS = Set.of(
        "uint8", "uint16", "uint32", "uint64", "uint128", "int8", "int16", "int32", "int64", "int128",
        "float32", "float64", "bool", "string", "bytes", "struct", "optional", "list", "array", "map",
        "enum", "sum", "int", "bits", "float16", "bfloat16", "set", "bag", "omap", "ref");

    /** Splits on every comma not nested inside {@code <>} or {@code []}. */
    private static List<String> splitTopLevel(String s) {
        var parts = new ArrayList<String>();
        int depth = 0, start = 0;
        for (int i = 0; i < s.length(); i++) {
            char ch = s.charAt(i);
            if (ch == '<' || ch == '[') depth++;
            else if (ch == '>' || ch == ']') depth--;
            else if (ch == ',' && depth == 0) { parts.add(s.substring(start, i)); start = i + 1; }
        }
        parts.add(s.substring(start));
        return parts;
    }

    /**
     * Every kind in the schema this library does not implement, sorted. An
     * unknown kind's parameters are not looked into, since nothing here knows
     * their shape.
     */
    static List<String> unsupportedKinds(SchemaField schema) {
        var missing = new TreeSet<String>();
        collectUnsupported(schema, missing);
        return new ArrayList<>(missing);
    }

    private static void collectUnsupported(SchemaField sf, Set<String> missing) {
        collectUnsupported(sf.type, missing);
        for (var f : sf.fields) collectUnsupported(f, missing);
        for (var v : sf.variants) if (v.payload != null) collectUnsupported(v.payload, missing);
        if (sf.key != null) collectUnsupported(sf.key, missing);
    }

    private static void collectUnsupported(String type, Set<String> missing) {
        int open = type.indexOf('<');
        String base = open < 0 ? type : type.substring(0, open);
        if (!KINDS.contains(base)) { missing.add(base); return; }
        if (open < 0 || base.equals("enum") || base.equals("sum") || base.equals("ref")) return;
        var params = splitTopLevel(type.substring(open + 1, type.endsWith(">") ? type.length() - 1 : type.length()));
        for (var p : base.equals("array") ? params.subList(0, 1) : params) collectUnsupported(p.trim(), missing);
    }

    // ─────────────────────────────────────────────────────────────────────────
    // Map helpers
    // ─────────────────────────────────────────────────────────────────────────

    /** The schemas of an entry's key and value, named "k" and "v". */
    private static SchemaField[] entrySchemas(SchemaField sf) {
        var k = sf.key;
        return new SchemaField[] {
            new SchemaField("k", k.type, k.fields, k.tags, k.variants, k.key),
            new SchemaField("v", splitMapTypes(sf.type)[1], sf.fields, Map.of()),
        };
    }

    /**
     * An omap, or a map whose key no JSON object can carry, travels as [key,
     * value] entries and is held as a list of Map.Entry, in order.
     */
    private static List<Map.Entry<Object, Object>> decodeEntries(SchemaField sf, JsonNode el) {
        var schemas = entrySchemas(sf);
        var out = new ArrayList<Map.Entry<Object, Object>>();
        for (var pair : el) {
            if (!pair.isArray() || pair.size() != 2)
                throw new IllegalArgumentException("an entry is a [key, value] pair, got " + pair);
            var tmp = new FieldMap();
            decodeField(tmp, schemas[0], pair.get(0));
            decodeField(tmp, schemas[1], pair.get(1));
            out.add(new java.util.AbstractMap.SimpleEntry<>(tmp.raw().get("k"), tmp.raw().get("v")));
        }
        return out;
    }

    @SuppressWarnings("unchecked")
    private static JsonNode encodeEntries(SchemaField sf, Object v, ObjectMapper mapper) {
        var schemas = entrySchemas(sf);
        var an = mapper.createArrayNode();
        for (var e : (List<Map.Entry<Object, Object>>) v) {
            an.add(mapper.createArrayNode()
                    .add(encodeField(schemas[0], e.getKey(), mapper))
                    .add(encodeField(schemas[1], e.getValue(), mapper)));
        }
        return an;
    }

    private static String[] splitMapTypes(String type) {
        var inner = type.substring(type.indexOf('<') + 1, type.length() - 1);
        int depth = 0;
        for (int i = 0; i < inner.length(); i++) {
            char ch = inner.charAt(i);
            if (ch == '<' || ch == '[') depth++;
            else if (ch == '>' || ch == ']') depth--;
            else if (ch == ',' && depth == 0)
                return new String[]{inner.substring(0, i).trim(), inner.substring(i + 1).trim()};
        }
        return new String[]{"", inner.trim()};
    }

    /**
     * Decodes every value through {@link #decodeField}, so a map supports exactly
     * the value types a bare field does.
     */
    private static Map<String, Object> decodeMap(String valType,
            List<SchemaField> nestedSchema, JsonNode el) {
        var valSf = new SchemaField("v", valType, nestedSchema, Map.of());
        var m = new LinkedHashMap<String, Object>();
        var it = el.fields();
        while (it.hasNext()) {
            var kv = it.next();
            var tmp = new FieldMap();
            decodeField(tmp, valSf, kv.getValue());
            m.put(kv.getKey(), tmp.raw().get("v"));
        }
        return m;
    }

    /** Inverse of {@link #decodeMap}: every value goes back out through {@link #encodeField}. */
    @SuppressWarnings("unchecked")
    private static JsonNode encodeMap(SchemaField sf, String valType, Object v, ObjectMapper mapper) {
        var valSf = new SchemaField("v", valType, sf.fields, Map.of());
        var src = (Map<String, Object>) v;
        var an = mapper.createObjectNode();
        var keys = new ArrayList<>(src.keySet());
        Collections.sort(keys);
        for (var k : keys) an.set(k, encodeField(valSf, src.get(k), mapper));
        return an;
    }

    // ─────────────────────────────────────────────────────────────────────────
    // Encode
    // ─────────────────────────────────────────────────────────────────────────

    public static ObjectNode encodeFieldMap(FieldMap fm, List<SchemaField> schema, ObjectMapper mapper) {
        var node = mapper.createObjectNode();
        for (var sf : schema) {
            var v = fm.raw().get(sf.name);
            if (v == null && !fm.raw().containsKey(sf.name)) continue;
            node.set(sf.name, encodeField(sf, v, mapper));
        }
        return node;
    }

    /** Inverse of decodeSum: a Variant becomes {tag: payload}. */
    private static JsonNode encodeSum(SchemaField sf, Object v, ObjectMapper mapper) {
        if (!(v instanceof Variant variant)) {
            throw new IllegalArgumentException("expected a Variant for sum field \"" + sf.name + "\"");
        }
        var sv   = sf.findVariant(variant.tag);
        var node = mapper.createObjectNode();
        if (sv.payload == null) node.putNull(variant.tag);
        else node.set(variant.tag, encodeField(sv.payload, variant.value, mapper));
        return node;
    }

    @SuppressWarnings("unchecked")
    private static JsonNode encodeField(SchemaField node, Object v, ObjectMapper mapper) {
        var sf = resolveRef(node);
        var type = sf.type;
        return switch (type) {
            // Java has no unsigned primitives: a u8/u16 at its max is stored
            // as -1, so encode through the unsigned view.
            case "uint8" -> new IntNode(Byte.toUnsignedInt((Byte) v));
            case "uint16" -> new IntNode(Short.toUnsignedInt((Short) v));
            case "int8","int16","int32" -> mapper.valueToTree(v);
            case "uint32" -> new LongNode(Integer.toUnsignedLong((Integer) v));
            case "uint64" -> new TextNode(Long.toUnsignedString((Long) v));
            case "int64" -> new TextNode(Long.toString((Long) v));
            case "uint128", "int128", "int" -> new TextNode(((BigInteger) v).toString());
            case "bits" -> {
                var sb = new StringBuilder();
                for (var b : (List<?>) v) sb.append((Boolean) b ? '1' : '0');
                yield new TextNode(sb.toString());
            }
            case "float32" -> {
                var bb = ByteBuffer.allocate(4).order(ByteOrder.LITTLE_ENDIAN);
                bb.putFloat((Float) v); yield new TextNode(bytesToHex(bb.array()));
            }
            case "float64" -> {
                var bb = ByteBuffer.allocate(8).order(ByteOrder.LITTLE_ENDIAN);
                bb.putDouble((Double) v); yield new TextNode(bytesToHex(bb.array()));
            }
            case "float16" -> halfHex(Half.float16Bits((Float) v));
            case "bfloat16" -> halfHex(Half.bfloat16Bits((Float) v));
            case "bool"   -> BooleanNode.valueOf((Boolean) v);
            case "string" -> new TextNode((String) v);
            case "bytes"  -> new TextNode(bytesToHex((byte[]) v));
            case "struct" -> encodeFieldMap((FieldMap) v, sf.fields, mapper);
            default -> {
                if (type.startsWith("list<")) yield encodeList(sf, type.substring(5, type.length()-1), v, mapper);
                if (type.startsWith("set<") || type.startsWith("bag<"))
                    yield encodeList(sf, type.substring(4, type.length() - 1), v, mapper);
                if (sf.key != null) yield encodeEntries(sf, v, mapper);
                if (type.startsWith("optional<")) yield encodeOptional(sf, type.substring(9, type.length()-1), v, mapper);
                if (type.startsWith("array<")) yield encodeList(sf, splitArrayType(type).elem(), v, mapper);
                if (type.startsWith("enum<")) yield mapper.createObjectNode().putNull((String) v);
                if (type.startsWith("sum<")) yield encodeSum(sf, v, mapper);
                if (type.startsWith("map<")) {
                    var parts = splitMapTypes(type);
                    yield encodeMap(sf, parts[1], v, mapper);
                }
                throw new IllegalArgumentException("unknown type \"" + type + "\"");
            }
        };
    }

    /**
     * Inverse of {@link #decodeList}: every element goes back out through
     * {@link #encodeField}, so the two directions cannot cover different element
     * types.
     */
    @SuppressWarnings("unchecked")
    private static JsonNode encodeList(SchemaField listSf, String elemType, Object v, ObjectMapper mapper) {
        var resolved = resolveRef(new SchemaField(listSf.name, elemType, listSf.fields, listSf.tags));
        var elem = resolved.type;
        var sf = new SchemaField(listSf.name, listSf.type, resolved.fields, listSf.tags);
        if (!LIST_ELEMS.contains(elem))
            throw new IllegalArgumentException("unsupported list element type \"" + elem + "\"");
        var an = mapper.createArrayNode();
        if (elem.equals("struct")) {
            ((List<FieldMap>) v).forEach(fm -> an.add(encodeFieldMap(fm, sf.fields, mapper)));
            return an;
        }
        var elemSf = new SchemaField("e", elem, sf.fields, sf.tags);
        ((List<?>) v).forEach(x -> an.add(encodeField(elemSf, x, mapper)));
        return an;
    }

    private static JsonNode encodeOptional(SchemaField sf, String elem, Object v, ObjectMapper mapper) {
        var tagged = mapper.createObjectNode();
        if (v == null) return tagged.putNull("none");
        if (elem.startsWith("optional<")) {
            if (!(v instanceof Some some))
                throw new IllegalArgumentException("expected a Some for nested option field \"" + sf.name + "\"");
            return tagged.set("some", encodeField(new SchemaField(sf.name, elem, sf.fields, sf.tags), some.value(), mapper));
        }
        return tagged.set("some", switch (elem) {
            case "string" -> new TextNode((String) v);
            case "struct" -> encodeFieldMap((FieldMap) v, sf.fields, mapper);
            default -> encodeField(new SchemaField(sf.name, elem, sf.fields, sf.tags), v, mapper);
        });
    }

    // ─────────────────────────────────────────────────────────────────────────
    // Hex utilities
    // ─────────────────────────────────────────────────────────────────────────

    private static int halfBits(JsonNode el) {
        byte[] b = hexToBytes(el.asText());
        if (b.length != 2) throw new IllegalArgumentException("expected 2 bytes of hex, got " + el);
        return (b[0] & 0xff) | (b[1] & 0xff) << 8;
    }

    private static TextNode halfHex(int bits) {
        return new TextNode(bytesToHex(new byte[] {(byte) bits, (byte) (bits >> 8)}));
    }

    /**
     * Conversions between float and the 16-bit float formats. Java 17 has no
     * binary16 type, so float16 is rounded by hand, the way the Go and Rust
     * libraries do it; a bfloat16 is a float32's top 16 bits.
     */
    static final class Half {
        private Half() {}

        /** f rounded to the nearest float16, ties to even; a NaN is made quiet. */
        static int float16Bits(float f) {
            long b = Double.doubleToRawLongBits(f);
            int sign = (int) (b >>> 63) << 15;
            int exp = (int) (b >>> 52) & 0x7ff;
            long mant = b & ((1L << 52) - 1);
            int inf = sign | 0x7c00;
            if (exp == 0x7ff) return mant == 0 ? inf : inf | (int) (mant >>> 42) | 0x200;
            if (exp == 0) return sign;
            long m = mant | 1L << 52;
            int e = exp - 1023 + 15;
            if (e <= 0) return sign | (int) roundShift(m, 42 + (1 - e));
            long r = roundShift(m, 42);
            if (r == 1L << 11) {
                r >>= 1;
                e++;
            }
            return e >= 31 ? inf : sign | e << 10 | (int) (r & 0x3ff);
        }

        /** The value a float16 holds, exactly. */
        static float float16Value(int bits) {
            int e = (bits >> 10) & 0x1f;
            int m = bits & 0x3ff;
            double x = e == 31 ? (m == 0 ? Double.POSITIVE_INFINITY : Double.longBitsToDouble(0x7ffL << 52 | (long) m << 42))
                    : e == 0 ? Math.scalb((double) m, -24) : Math.scalb((double) (m | 0x400), e - 25);
            return (float) ((bits & 0x8000) != 0 ? -x : x);
        }

        /** f rounded to the nearest bfloat16, ties to even; a NaN is made quiet. */
        static int bfloat16Bits(float f) {
            int bits = Float.floatToRawIntBits(f);
            if ((bits & 0x7fffffff) > 0x7f800000) return (bits >>> 16) | 0x0040;
            return ((bits + 0x7fff + ((bits >>> 16) & 1)) >>> 16) & 0xffff;
        }

        private static long roundShift(long m, int s) {
            if (s > 63) return 0;
            long q = m >>> s, rem = m & ((1L << s) - 1), half = 1L << (s - 1);
            return rem > half || (rem == half && (q & 1) == 1) ? q + 1 : q;
        }
    }

    public static String bytesToHex(byte[] b) {
        var sb = new StringBuilder(b.length * 2);
        for (byte x : b) sb.append(String.format("%02x", x & 0xff));
        return sb.toString();
    }

    public static byte[] hexToBytes(String hex) {
        int len = hex.length();
        byte[] out = new byte[len / 2];
        for (int i = 0; i < len; i += 2)
            out[i / 2] = (byte) Integer.parseInt(hex, i, i + 2, 16);
        return out;
    }

    private static void emitError(PrintStream out, ObjectMapper mapper, String id, String op, String status, String error) {
        var r = mapper.createObjectNode();
        r.put("id", id); r.put("op", op); r.put("status", status); r.put("error", error);
        try {
            out.println(mapper.writeValueAsString(r));
        } catch (com.fasterxml.jackson.core.JsonProcessingException e) {
            throw new UncheckedIOException(e);
        }
    }

    // --- Model annotations ---------------------------------------------------

    /** Marks a class as a Serify model. */
    @java.lang.annotation.Retention(java.lang.annotation.RetentionPolicy.RUNTIME)
    @java.lang.annotation.Target(java.lang.annotation.ElementType.TYPE)
    public @interface SerifyModel {}

    /** Maps a field to a serify schema key.  Defaults to the field name. */
    @java.lang.annotation.Retention(java.lang.annotation.RetentionPolicy.RUNTIME)
    @java.lang.annotation.Target(java.lang.annotation.ElementType.FIELD)
    public @interface SerifyField {
        /** Override the schema key (default: field name). */
        String value() default "";
    }

    /** Reflection helpers for @SerifyModel / @SerifyField. */
    public static final class SerifyModelHelper {
        /**
         * Default schema key for a field: {@code entryId} becomes {@code entry_id}.
         * Java fields are camelCase and schema keys are snake_case, so bridging
         * the two is the library's job — give @SerifyField a value to override.
         */
        private static String defaultKey(String fieldName) {
            var sb = new StringBuilder(fieldName.length() + 4);
            for (int i = 0; i < fieldName.length(); i++) {
                char c = fieldName.charAt(i);
                if (Character.isUpperCase(c)) {
                    if (i != 0) sb.append('_');
                    sb.append(Character.toLowerCase(c));
                } else {
                    sb.append(c);
                }
            }
            return sb.toString();
        }

        /** Convert a @SerifyModel instance to a FieldMap. */
        public static FieldMap toFieldMap(Object obj) {
            var fm = new FieldMap();
            for (var field : obj.getClass().getDeclaredFields()) {
                if (!field.isAnnotationPresent(SerifyField.class)) continue;
                var ann   = field.getAnnotation(SerifyField.class);
                var key   = !ann.value().isEmpty() ? ann.value() : defaultKey(field.getName());
                try {
                    field.setAccessible(true);
                    var val = field.get(obj);
                    // A sealed interface is Java's sum type, so a field declared
                    // with one is a sum — see toVariant.
                    if (field.getType().isSealed()) fm.raw().put(key, toVariant(field.getType(), val));
                    else setFieldMapValue(fm, key, val);
                } catch (IllegalAccessException e) {
                    throw new IllegalStateException("cannot read field " + field.getName() + " of " + obj.getClass().getName(), e);
                }
            }
            return fm;
        }

        /**
         * Convert a model to the value under test: a sealed interface is a sum,
         * rendered as its Variant; any other model is a record.
         */
        public static Object toValue(Object obj) {
            for (var c = obj.getClass(); c != null; c = c.getSuperclass()) {
                for (var i : c.getInterfaces()) if (i.isSealed()) return toVariant(i, obj);
            }
            return toFieldMap(obj);
        }

        /** The inverse of {@link #toValue}. */
        @SuppressWarnings("unchecked")
        public static <T> T fromValue(Object value, Class<T> cls) {
            if (cls.isSealed()) {
                if (!(value instanceof Variant v)) {
                    throw new IllegalArgumentException(cls.getSimpleName() + " is a sum, but the value under test is a "
                            + value.getClass().getSimpleName());
                }
                return (T) fromVariant(cls, v);
            }
            if (!(value instanceof FieldMap fm)) {
                throw new IllegalArgumentException(cls.getSimpleName() + " is a record, but the value under test is a "
                        + value.getClass().getSimpleName() + ": a sum under test has a sealed interface for its model");
            }
            return fromFieldMap(fm, cls);
        }

        /** Populate a @SerifyModel from a FieldMap. */
        public static <T> T fromFieldMap(FieldMap fm, Class<T> cls) {
            try {
                var obj = cls.getDeclaredConstructor().newInstance();
                for (var field : cls.getDeclaredFields()) {
                    if (!field.isAnnotationPresent(SerifyField.class)) continue;
                    var ann = field.getAnnotation(SerifyField.class);
                    var key = !ann.value().isEmpty() ? ann.value() : defaultKey(field.getName());
                    if (!fm.raw().containsKey(key)) {
                        throw new NoSuchElementException("field \"" + key + "\" not found");
                    }
                    var val = fm.raw().get(key);
                    field.setAccessible(true);
                    if (field.getType().isSealed() && val instanceof Variant v) {
                        field.set(obj, fromVariant(field.getType(), v));
                    } else {
                        field.set(obj, revive(field, val));
                    }
                }
                return obj;
            } catch (ReflectiveOperationException e) {
                throw new RuntimeException("Failed to construct " + cls.getName(), e);
            }
        }

        // A sealed interface is Java's sum type, and it is all the binding needs:
        // getPermittedSubclasses() names the arms and each arm's record
        // components give its payload. No converter, no registration.
        //
        // The arity rule is the same one every serify binding uses, because a
        // sum is a sum-of-products:
        //
        //     0 components -> a unit variant, no payload
        //     1 component  -> that component's value is the payload
        //     N components -> the payload is a struct holding the N components

        /** Schema tag for an arm: its simple name in snake_case. */
        private static String armTag(Class<?> arm) {
            return defaultKey(arm.getSimpleName());
        }

        private static RecordComponent[] armComponents(Class<?> arm) {
            var rcs = arm.getRecordComponents();
            if (rcs == null) {
                throw new IllegalArgumentException(
                        arm.getName() + " is a sum arm, so it must be a record — "
                        + "its components are the variant's payload");
            }
            return rcs;
        }

        private static Object component(Object arm, RecordComponent rc) {
            try {
                var accessor = rc.getAccessor();
                accessor.setAccessible(true);
                return accessor.invoke(arm);
            } catch (ReflectiveOperationException e) {
                throw new RuntimeException("reading sum payload " + rc.getName(), e);
            }
        }

        /** Render the active arm of a sealed hierarchy as a Variant. */
        private static Variant toVariant(Class<?> sealed, Object val) {
            if (val == null) throw new IllegalArgumentException(sealed.getSimpleName() + " is unset");
            var arm = val.getClass();
            if (!sealed.isAssignableFrom(arm)) {
                throw new IllegalArgumentException(arm.getName() + " is not a " + sealed.getSimpleName());
            }
            var rcs = armComponents(arm);
            if (rcs.length == 0) return new Variant(armTag(arm), null);
            if (rcs.length == 1) {
                var payload = component(val, rcs[0]);
                // A single payload that is itself a model travels as a struct.
                if (rcs[0].getType().isAnnotationPresent(SerifyModel.class)) {
                    payload = toFieldMap(payload);
                }
                return new Variant(armTag(arm), payload);
            }
            var payload = new FieldMap();
            for (var rc : rcs) setFieldMapValue(payload, defaultKey(rc.getName()), component(val, rc));
            return new Variant(armTag(arm), payload);
        }

        /** Rebuild the active arm of a sealed hierarchy from a Variant. */
        private static Object fromVariant(Class<?> sealed, Variant v) {
            for (var arm : sealed.getPermittedSubclasses()) {
                if (!armTag(arm).equals(v.tag)) continue;
                var rcs = armComponents(arm);
                var args = new Object[rcs.length];
                if (rcs.length == 1) {
                    args[0] = rcs[0].getType().isAnnotationPresent(SerifyModel.class)
                            ? fromFieldMap((FieldMap) v.value, rcs[0].getType())
                            : v.value;
                } else if (rcs.length > 1) {
                    if (!(v.value instanceof FieldMap payload)) {
                        throw new IllegalArgumentException(
                                "variant \"" + v.tag + "\" needs a struct payload");
                    }
                    for (int i = 0; i < rcs.length; i++) {
                        var key = defaultKey(rcs[i].getName());
                        if (!payload.raw().containsKey(key)) {
                            throw new NoSuchElementException(
                                    "variant \"" + v.tag + "\": field \"" + key + "\" not found");
                        }
                        args[i] = payload.raw().get(key);
                    }
                }
                try {
                    var types = new Class<?>[rcs.length];
                    for (int i = 0; i < rcs.length; i++) types[i] = rcs[i].getType();
                    var ctor = arm.getDeclaredConstructor(types);
                    ctor.setAccessible(true);
                    return ctor.newInstance(args);
                } catch (ReflectiveOperationException e) {
                    throw new RuntimeException("constructing sum arm " + arm.getName(), e);
                }
            }
            var known = new StringBuilder();
            for (var arm : sealed.getPermittedSubclasses()) {
                if (known.length() > 0) known.append(", ");
                known.append(armTag(arm));
            }
            throw new IllegalArgumentException(
                    "unknown variant \"" + v.tag + "\" (declared: " + known + ")");
        }

        @SuppressWarnings("unchecked")
        private static void setFieldMapValue(FieldMap fm, String key, Object val) {
            // A null is a field, not an absent one: it is how an optional<T>
            // says "no value", and skipping it would silently omit the key.
            if (val == null) { fm.raw().put(key, null); return; }
            if (val instanceof Byte v)          fm.setU8(key, v);
            else if (val instanceof Short v)    fm.setU16(key, v);
            else if (val instanceof Integer v)  fm.setU32(key, v);
            else if (val instanceof Long v)     fm.setU64(key, v);
            else if (val instanceof Float v)    fm.setF32(key, v);
            else if (val instanceof Double v)   fm.setF64(key, v);
            else if (val instanceof Boolean v)  fm.setBool(key, v);
            else if (val instanceof String v)   fm.setString(key, v);
            else if (val instanceof byte[] v)   fm.setBytes(key, v);
            else if (val instanceof BigInteger v) fm.setBig(key, v);
            else if (val instanceof Variant v)  fm.raw().put(key, v);
            else if (val instanceof List<?> v) {
                // Store the list as-is: the schema, not the first element,
                // decides the element type on the wire. A list<struct> is the one
                // element type that needs converting, since the encoder speaks
                // FieldMap, not models.
                fm.raw().put(key, v.stream().map(SerifyModelHelper::flatten).toList());
            }
            else if (val instanceof FieldMap v) fm.setStruct(key, v);
            else if (val instanceof Map<?,?> v) {
                var out = new LinkedHashMap<String, Object>(v.size());
                for (var e : v.entrySet()) out.put((String) e.getKey(), flatten(e.getValue()));
                fm.setMap(key, out);
            }
            else if (isModel(val.getClass())) fm.setStruct(key, toFieldMap(val));
            else fm.setString(key, val.toString());
        }

        /** Is this a class the worker annotated with @SerifyModel? */
        private static boolean isModel(Class<?> cls) {
            return cls.isAnnotationPresent(SerifyModel.class);
        }

        /**
         * A nested model becomes a FieldMap; anything else passes through.
         *
         * Without this a nested struct falls to {@code setString(key,
         * val.toString())} and goes out as its own class name, and a
         * list<struct> or map<K,struct> carries models the encoder cannot speak.
         */
        private static Object flatten(Object v) {
            return v != null && isModel(v.getClass()) ? toFieldMap(v) : v;
        }

        /**
         * The way back: rebuild whatever the field declares out of the FieldMaps
         * the decoder produced. Java erases the element type at runtime, but
         * {@code Field.getGenericType()} still carries it, so a
         * {@code List<Address>} or {@code Map<String, Address>} can be restored
         * without the model naming its own class.
         */
        private static Object revive(java.lang.reflect.Field field, Object val) {
            if (val == null) return null;
            var type = field.getType();
            if (val instanceof FieldMap fmv && isModel(type)) return fromFieldMap(fmv, type);
            var arg = typeArg(field, type == Map.class || Map.class.isAssignableFrom(type) ? 1 : 0);
            if (arg == null || !isModel(arg)) return val;
            if (val instanceof List<?> list) {
                return list.stream().map(x -> x instanceof FieldMap f ? fromFieldMap(f, arg) : x).toList();
            }
            if (val instanceof Map<?,?> m) {
                var out = new LinkedHashMap<String, Object>(m.size());
                for (var e : m.entrySet()) {
                    out.put((String) e.getKey(),
                            e.getValue() instanceof FieldMap f ? fromFieldMap(f, arg) : e.getValue());
                }
                return out;
            }
            return val;
        }

        /** The i-th actual type argument of a field's declared type, or null. */
        private static Class<?> typeArg(java.lang.reflect.Field field, int i) {
            if (!(field.getGenericType() instanceof java.lang.reflect.ParameterizedType p)) return null;
            var args = p.getActualTypeArguments();
            return i < args.length && args[i] instanceof Class<?> c ? c : null;
        }
    }
}
