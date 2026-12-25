// Package scaffold finds the files of a project that a manifest should
// describe, and writes a first manifest for them. It has no model and opens
// no network connection: every field comes from the name and the text of a
// file, and the same tree always gives the same bytes.
//
// Scan is the search. Include patterns say which files are wanted; without
// any, DefaultIncludes applies. A pattern has the path as its text: "*",
// "?" and "[a-z]" match inside one segment, and "**" matches any number of
// segments, none included. Letter case counts. Three groups of files are
// left out whatever the patterns say:
//
//   - a directory whose name starts with a dot, and one with a name that is
//     usual for dependencies and build output (ExcludedDirectories), unless
//     an include pattern writes the path of the directory out;
//   - a directory below the top with a manifest of its own, called
//     knowledge.yaml or by the name of the manifest in the root: it is
//     described there (SPEC §1.3);
//   - symbolic links and everything else that is not a regular file, and a
//     name that cannot be a unit path.
//
// A file whose type is not known, such as an image, is taken only for a
// pattern that ends in literal text ("docs/*.png"). A .gitignore file is not
// read: what a manifest describes does not depend on the version control
// system, and a file that is ignored and wanted would go missing without a
// word. Exclude patterns do that work.
//
// Build turns the files into a manifest. A unit has
//
//   - id: the path without its extension, in lower case, with a hyphen for
//     everything an id cannot hold. When two paths give one id, both get
//     their extension, and a part of the digest of the path if that is not
//     enough, so an id depends on the files that share it and not on their
//     order;
//   - intent: the first heading and one sentence on what the file is about:
//     the description in its front matter, in its OpenAPI info or in its JSON
//     Schema, or else its first paragraph. A heading that is a question stays
//     alone. A file with neither gets a question that names the path;
//   - scope: global for a file at the top, project for one directory down,
//     module below that;
//   - audience: agent for the files that are written for agents (AGENTS.md,
//     CLAUDE.md, llms.txt), human and agent for the others;
//   - format, and kind: schema for an interface description, from the
//     extension and, for YAML and JSON, the first keys of the document;
//   - depends_on: the scanned files that a Markdown file links to. A link
//     that would close a cycle is left out;
//   - the computed fields of package sync;
//   - x-dkcp-review: scaffold. It says that no person has confirmed any of
//     this. There is no validated field, for the same reason.
//
// Patterns that are not the defaults are written to the manifest, in the
// extension field x-dkcp-scan, and Patterns reads them.
package scaffold
