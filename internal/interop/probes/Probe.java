import java.nio.charset.StandardCharsets;
import java.nio.file.Path;
import java.time.temporal.Temporal;
import java.util.ArrayList;
import java.util.Collection;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

import no.cantara.kcp.KcpParser;
import no.cantara.kcp.model.KnowledgeManifest;
import no.cantara.kcp.model.Relationship;
import org.yaml.snakeyaml.Yaml;

/**
 * Calls the reference Java parser and prints what the fields of each manifest parsed to, as JSON.
 *
 * <pre>java -cp &lt;parser jar&gt;:&lt;snakeyaml jar&gt; Probe.java     the request on standard input, as JSON</pre>
 *
 * The probe adds no rule: it reads the components of the parsed records and writes them down.
 */
public final class Probe {
    public static void main(String[] args) throws Exception {
        // JSON is YAML, so the parser's own YAML library reads the request.
        Map<String, List<String>> request =
                new Yaml().load(new String(System.in.readAllBytes(), StandardCharsets.UTF_8));
        List<Object> results = new ArrayList<>();
        for (String file : request.get("manifests")) {
            KnowledgeManifest manifest;
            try {
                manifest = KcpParser.parse(Path.of(file));
            } catch (Exception refused) {
                results.add(Map.of("parse_error", true));
                continue;
            }
            Map<String, Object> values = new LinkedHashMap<>();
            pick(values, manifest, "", request.get("root_fields"));
            for (int i = 0; i < manifest.units().size(); i++) {
                pick(values, manifest.units().get(i), "units." + i + ".", request.get("unit_fields"));
            }
            for (int i = 0; i < manifest.relationships().size(); i++) {
                // The model names the two ends fromId and toId.
                Relationship r = manifest.relationships().get(i);
                Map<String, Object> ends = new LinkedHashMap<>();
                ends.put("from", r.fromId());
                ends.put("to", r.toId());
                ends.put("type", r.type());
                pick(values, ends, "relationships." + i + ".", request.get("relationship_fields"));
            }
            Map<String, Object> result = new LinkedHashMap<>();
            result.put("parse_error", false);
            result.put("values", values);
            results.add(result);
        }
        StringBuilder out = new StringBuilder();
        write(out, results);
        System.out.write(out.toString().getBytes(StandardCharsets.UTF_8));
        System.out.flush();
    }

    private static void pick(Map<String, Object> out, Object from, String prefix, List<String> fields) throws Exception {
        for (String field : fields) {
            Object value = from;
            for (String hop : field.split("\\.")) {
                value = read(value, hop);
            }
            if (value != null && !(value instanceof Collection<?> c && c.isEmpty())) {
                out.put(prefix + field, value);
            }
        }
    }

    /** Reads a map entry, or a record component by its name in the manifest (snake_case). */
    private static Object read(Object node, String name) throws Exception {
        if (node instanceof Map<?, ?> map) {
            return map.get(name);
        }
        if (node == null || !node.getClass().isRecord()) {
            return null;
        }
        for (var component : node.getClass().getRecordComponents()) {
            if (component.getName().equals(camelCase(name))) {
                return component.getAccessor().invoke(node);
            }
        }
        return null;
    }

    private static String camelCase(String name) {
        StringBuilder out = new StringBuilder();
        for (String part : name.split("_")) {
            out.append(out.isEmpty() ? part : Character.toUpperCase(part.charAt(0)) + part.substring(1));
        }
        return out.toString();
    }

    private static void write(StringBuilder out, Object value) {
        switch (value) {
            case null -> out.append("null");
            case Boolean b -> out.append(b);
            case Number n -> out.append(n);
            case Map<?, ?> map -> {
                String separator = "{";
                for (var entry : map.entrySet()) {
                    out.append(separator);
                    write(out, String.valueOf(entry.getKey()));
                    out.append(':');
                    write(out, entry.getValue());
                    separator = ",";
                }
                out.append(map.isEmpty() ? "{}" : "}");
            }
            case Collection<?> list -> {
                String separator = "[";
                for (Object item : list) {
                    out.append(separator);
                    write(out, item);
                    separator = ",";
                }
                out.append(list.isEmpty() ? "[]" : "]");
            }
            // A date is written as its ISO 8601 text.
            case Temporal t -> write(out, t.toString());
            default -> {
                out.append('"');
                for (char c : String.valueOf(value).toCharArray()) {
                    if (c == '"' || c == '\\') {
                        out.append('\\').append(c);
                    } else if (c < 0x20) {
                        out.append(String.format("\\u%04x", (int) c));
                    } else {
                        out.append(c);
                    }
                }
                out.append('"');
            }
        }
    }
}
