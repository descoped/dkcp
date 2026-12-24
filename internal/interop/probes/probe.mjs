// Calls single functions of the reference TypeScript packages and prints what they return as JSON.
//
//   node probe.mjs <dist directory of the reference CLI> <operation>      cases on standard input, as JSON
//
// The probe adds no rule: it passes the input on and writes the answer down. Every input is a local file or is in
// the request, so nothing here opens a network connection.
import { createRequire } from "node:module";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { pathToFileURL } from "node:url";

const [dist, operation] = process.argv.slice(2);
const load = (name) => import(pathToFileURL(join(dist, name)).href);
const cases = JSON.parse(readFileSync(0, "utf8"));

const operations = {
  async values({ manifests, root_fields, unit_fields, relationship_fields }) {
    const { parseFile } = await load("parser.js");
    return manifests.map((file) => {
      let m;
      try {
        m = parseFile(file);
      } catch {
        return { parse_error: true };
      }
      const values = {};
      const pick = (from, prefix, fields) => {
        for (const field of fields) {
          let v = from;
          for (const hop of field.split(".")) v = v === null || v === undefined ? undefined : v[hop];
          if (v === null || v === undefined || (Array.isArray(v) && v.length === 0)) continue;
          values[prefix + field] = v;
        }
      };
      pick(m, "", root_fields);
      m.units.forEach((u, i) => pick(u, `units.${i}.`, unit_fields));
      // The model names the two ends from_id and to_id.
      (m.relationships ?? []).forEach((r, i) =>
        pick({ from: r.from_id, to: r.to_id, type: r.type }, `relationships.${i}.`, relationship_fields));
      return { parse_error: false, values };
    });
  },

  async signature(list) {
    const { verifyEnvelope } = await load("signature.js");
    return list.map(({ manifest, envelope }) => {
      const r = verifyEnvelope(Buffer.from(manifest, "base64"), Buffer.from(envelope, "base64"));
      if (r.outcome !== "verified") return { result: r.outcome, reason: r.reason };
      const line = (status) => (c) => [c.position, `${c.position} ${c.key_id} ${c.algorithm} ${status}`];
      const all = [...r.candidates.map(line("verified")), ...r.unsupported.map(line("unsupported"))];
      return { result: r.outcome, candidates: all.sort((a, b) => a[0] - b[0]).map((c) => c[1]) };
    });
  },

  async digest(list) {
    const { computeContentDigest } = await load("validator.js");
    return list.map(({ dir, path, algorithm }) => {
      const digest = computeContentDigest(join(dir, path), algorithm);
      return digest === undefined ? { error: "no digest" } : { digest };
    });
  },

  async composition(list) {
    const { resolveComposition, renderManifest } = await load("render.js");
    const yaml = createRequire(join(dist, "cli.js"))("js-yaml");
    const out = [];
    for (const { dir, entry } of list) {
      const manifestPath = join(dir, entry);
      try {
        const doc = yaml.load(readFileSync(manifestPath, "utf8")) ?? {};
        const resolved = await resolveComposition(doc, dirname(manifestPath), undefined);
        const includes = resolved.map((r) => `${r.source} ${r.verification}`);
        // An origin is given so that the renderer does not read one from the git configuration, and no key file.
        const r = renderManifest({
          manifestPath, keysPath: join(dir, "no-keys.yaml"), origin: "interop.example/case", resolvedIncludes: resolved,
        });
        if (!r.ok) out.push({ error: r.reason, includes, units: [] });
        else out.push({ includes, units: (yaml.load(r.text).units ?? []).map((u) => String(u.id ?? "")) });
      } catch (err) {
        out.push({ error: err instanceof Error ? err.message.split("\n")[0] : String(err), includes: [], units: [] });
      }
    }
    return out;
  },
};

process.stdout.write(JSON.stringify(await operations[operation](cases)));
