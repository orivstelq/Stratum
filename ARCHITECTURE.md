# Architecture RFC 001

SPEC.md defines scope and public behavior for manifest version 1.

## Manifest

Example (the referenced files must exist):

```toml
version = 1

[environments.base]
layers = ["config/base.toml"]

[environments.production]
imports = ["base"]
layers = ["config/production.yaml", "config/runtime.env"]
schema = "config/schema.json"
inherit = ["PATH"]

[environments.production.host]
"/DB_POOL_SIZE" = "DB_POOL_SIZE_OVERRIDE"

[environments.production.exports]
DB_POOL_SIZE = "/DB_POOL_SIZE"
DATABASE_URL = "/DATABASE_URL"
```

Only these fields are accepted. Version, environments and at least one named environment are required. Environment names match `[A-Za-z0-9_-]+`. Arrays of imports/layers default empty; maps default empty. Imports refer to environments in the same manifest only. Expand imports depth-first in listed order, then own files, then own host mappings (sorted by target pointer). Repeated imports in separate branches are applied again; detect cycles on the active path. Imports contribute layers/host mappings only, not schema, exports or inheritance settings. Host mappings are required when declared and insert string values; reject missing variables, overlapping target paths within the same host map, or conflicts with existing types. Create missing map parents, reject non-map parents. Export and host names must match `[A-Za-z_][A-Za-z0-9_]*`. No globbing, discovery or remote files. File formats inferred from `.toml`, `.yaml`, `.yml`, `.json`, `.env` or basename `.env`; reject other names/extensions. Relative paths resolve from the manifest directory; absolute paths and symlinks are allowed for trusted inputs, not a sandbox. Read regular files only.

## Typed tree and parsing

A concrete tagged value owns its children and source. Avoid `map[string]any` as the resolution contract. Map keys are literal case-sensitive strings. Every layer is a map at the root. Terminal paths use JSON Pointer (`~0` for `~`, `~1` for `/`); no dotted aliases or array-index traversal in v1. Empty pointer denotes root for internal traversal, not explain. Arrays can contain nested supported values but are treated as a single terminal for resolution, provenance and diff. Map ordering is irrelevant; array ordering matters. Compare integers and floats as distinct kinds. Float equality is binary64 numeric equality; signed zero compares equal. Integer syntax is int64; decimal/exponent syntax is finite binary64 (normal rounding documented; reject overflow and underflow to zero for nonzero literals). JSON numbers must not first pass through float64; use lexical parsing. Preserve integer/float distinction in machine output with explicit kind metadata, not JSON number spelling alone.

JSON: exactly one document; reject duplicate object keys at every depth, invalid UTF-8 and unpaired Unicode surrogate escapes. Use standard-library token decoding with checks; do not rely on map unmarshaling for duplicates.

TOML: use a maintained parser, reject timestamps/dates/times and nonfinite floats; preserve TOML numeric kinds and reject unsupported values. Validate duplicate definitions via parser. File/key provenance is sufficient if positions cannot be obtained reliably; do not build a second TOML parser just for positions.

YAML: one document; string keys only, no anchors, aliases, merge keys, explicit tags or directives. Support quoted/block strings and ordinary plain strings; implicit null is `null` or `~`, booleans are lowercase `true`/`false`, numbers use JSON numeric syntax. Reject other implicitly typed constructs (e.g. timestamps, octal/hex, `True`, `.nan`) rather than coerce; plain strings with ordinary nonnumeric text remain strings. Reject implicit empty null (write `null` explicitly). Reject duplicate keys before decoding maps. Use node positions when available.

Dotenv: UTF-8 line-oriented `NAME=VALUE`, blank lines and full-line comments; allow horizontal whitespace around name and `=`. Trim outer horizontal whitespace of unquoted values; retain interior whitespace and `#` literally. Single/double quoted values are literal with matching closing quote and only trailing horizontal whitespace; no escaping, multiline values, inline comments, `export` prefix or expansion. Reject duplicate names and malformed lines; empty value is empty string. Accept LF and CRLF. File/key/line provenance required.

Initial resource ceilings: 4 MiB per input, 64 MiB cumulative input per resolution (including repeated imports), 64 nested value levels, 100,000 value nodes cumulative, 128 expanded file layers, 64 import depth and 1,024 environment visits. Count repeated imports against limits. Reject before unsafe recursion/allocation where practical; library parsing limits must be assessed separately. No claim of hostile-input sandboxing.

## Resolution, inspection and execution

Store source (kind, file or host variable name, pointer, optional one-based line/column) and ordered value/source history for terminal paths. Replacing an array replaces its entire terminal; merge maps without leaving stale empty-map provenance. A secret reference is a logical string with a distinct reference marker. Taint is sticky across overrides; conservatively redact sensitive path histories and diff values on both sides if either is tainted. References inside arrays are rejected. An exact `secret://`-prefixed string with unsupported/malformed reference syntax is an error. No literal escape for that reserved prefix in v1. Only declared references are tracked as sensitive; users must not store plaintext credentials in ordinary layers. Host mappings are ordinary strings, not automatic secret sources. Do not print host values in diagnostics.

Output: deterministic sorted terminal paths. Explain returns path, kind, value (redacted if sensitive), winner and ordered history. Diff returns records with path, change (`added`, `removed`, `changed`), and old/new typed values when present; distinguish absent from null. A changed reference identity is a change even when both values are redacted. Human output is plain text; JSON uses a single document on stdout with explicit kind and sensitivity fields. Do not put raw input or secret values in diagnostics. Verify with unresolved references and schema reports incomplete validation, not success; run validates actual values using an offline JSON Schema loader (local schema only; permit in-document references, reject external references). Limit schema input like other inputs. Use generic safe schema diagnostics for run; include safe structural paths only.

Exports encode strings literally, booleans as `true`/`false`, int64 in base 10 and floats using round-trip decimal formatting; reject null, maps and arrays. Duplicate destinations are manifest errors. Missing allowlisted host variables are omitted. Explicit exports override allowed host variables. Commands containing a slash must be absolute; bare names search only absolute entries in child PATH (reject empty/relative entries). Execute with workspace invocation directory as cwd; no shell or implicit directory change. Forward SIGINT/SIGTERM to child process group, wait/reap, escalate after a documented grace interval; return 128+signal for signaled child. Child stdout/stderr are passthrough and outside redaction guarantee. No claim of isolation from trusted program behavior or escaped process groups.

## Implementation and resource accounting

The TOML lexical pass checks depth and numeric underflow. For documents containing only independent top-level assignments, it also records the raw key offset every 128 expressions. Each batch goes through the same stable decoder. A document-wide map rejects repeated decoded names, including equivalent quoted keys. A single dotted key or table header requires whole-document decoding. Key offsets come from the pinned parser, never a line split. TOML and YAML may allocate library structures before normalized node accounting.

Every resolution owns its newly parsed layers. The merge transfers children and appends terminal revisions. It can process siblings in any order because a conflict reports only the incoming file and discards the partial resolution. The earlier reference pass still visits candidate keys in order for deterministic error priority. Empty maps stop being terminals when populated. History projections copy mutable payloads, including arrays of maps. Source path segments are immutable. Traversal sorts escaped segments with a trailing slash on nonterminal maps, then looks up each value. Diff pulls two ordered streams and renders changes incrementally.

`verify --all` loads one manifest and one host snapshot. After the 32-name preflight, it performs ordinary resolutions and offline checks sequentially, retaining only summaries. Every name gets a fresh budget including the manifest, repeated imports, mapped host values and schema. The maximum aggregate accounting is 2 GiB of input, 3.2 million nodes, 4,096 layers and 32,768 environment visits. These are cumulative limits, not a bound on heap size or evaluation time. There is no persistent cache or implicit schema sharing. A changed file can be observed by a later check. Use a stable checkout for repeatable results. See [JSON output](docs/json-output.md).

The schema compiler uses embedded metaschemas and a loader that denies all external retrieval. A policy pass checks reference targets, including embedded resource identifiers. Numeric literals in schemas allow up to 1,024 mantissa digits and exponent magnitude 4,096. Instance int64 values remain exact. Binary64 fractions use round-trip decimal notation. The pinned validator provides no independent work budget.

Child environment construction counts the final sorted entries after overrides, including `=` and terminating NUL, against a separate 64 MiB limit. Operating systems can reject smaller payloads. Launch uses the invocation directory and a new Unix process group. Pending signals are checked between preparation phases. A one-second grace period precedes escalation. Darwin checks group membership on EPERM to distinguish a zombie-only group. See [security boundaries](SECURITY.md) and [dependency notices](THIRD_PARTY_NOTICES.md).
