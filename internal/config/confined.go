//go:build stratum_confined

package config

// The confined adapter deliberately leaves the original resolver and its
// compiled CLI entry points unchanged. It shares the parser, manifest
// validation, typed merge, reference and schema machinery; only selection
// and opening of files and the associated resolution orchestration differ.

import (
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/orivstelq/stratum/internal/reviewpath"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Keep initialization of the legacy config package unchanged; this error is
// needed only by entry points reachable from the confined adapter.
func originError() error { return errors.New("confined input unavailable") }

// Origin holds a directory descriptor for a role selected by a trusted
// launcher. Roots must be staged from approved regular blobs and kept
// immutable, separately mounted read-only during evaluation. os.Root does
// not exclude nested mountpoints or devices; staging and the host observer
// establish those additional guarantees.
type Origin struct {
	root     *os.Root
	identity fs.FileInfo
	observe  func(string, fs.FileInfo) // package-local synthetic test observer
}

func openOrigin(path string) (*Origin, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == string(filepath.Separator) {
		return nil, originError()
	}
	before, err := os.Lstat(path)
	if err != nil || !before.IsDir() {
		return nil, originError()
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, originError()
	}
	info, err := root.Stat(".")
	if err != nil || !info.IsDir() || !os.SameFile(before, info) {
		_ = root.Close()
		return nil, originError()
	}
	return &Origin{root: root, identity: info}, nil
}

// Origins binds the three distinct roles for a single review. Close retains
// ownership of their descriptors until both resolution and verification finish.
type Origins struct {
	Base, Candidate, Trusted *Origin
}

func OpenOrigins(base, candidate, trusted string) (*Origins, error) {
	paths := []string{base, candidate, trusted}
	for i, a := range paths {
		for _, b := range paths[i+1:] {
			if a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/") {
				return nil, originError()
			}
		}
	}
	origins := &Origins{}
	opened := []**Origin{&origins.Base, &origins.Candidate, &origins.Trusted}
	for i, name := range paths {
		origin, err := openOrigin(name)
		if err != nil {
			origins.Close()
			return nil, err
		}
		*opened[i] = origin
		for j := 0; j < i; j++ {
			if os.SameFile((*opened[j]).identity, origin.identity) ||
				containsIdentity(paths[j], origin.identity) || containsIdentity(name, (*opened[j]).identity) {
				origins.Close()
				return nil, originError()
			}
		}
	}
	return origins, nil
}

// The launcher also supplies stable separate mounts; compare ancestor identities
// to catch roots whose trusted paths reach the same directory through aliases.
func containsIdentity(path string, identity fs.FileInfo) bool {
	for parent := filepath.Dir(path); parent != path; path, parent = parent, filepath.Dir(parent) {
		if info, err := os.Stat(parent); err != nil || os.SameFile(info, identity) {
			return true
		}
	}
	return false
}

func (o *Origins) Close() {
	for _, origin := range []*Origin{o.Base, o.Candidate, o.Trusted} {
		if origin != nil {
			_ = origin.root.Close()
		}
	}
}

// Read checks type and reads bounded bytes from the actual role-scoped opened
// descriptor. The additional link checks apply the immutable staging contract;
// only OpenFile on the origin descriptor enforces the filesystem boundary.
func (o *Origin) Read(name string, limit int) ([]byte, error) {
	if o == nil || o.root == nil || !reviewpath.Valid(name) || limit < 0 || limit > MaxInputBytes {
		return nil, originError()
	}
	parts := strings.Split(name, "/")
	var expected fs.FileInfo
	for i := range parts {
		info, err := o.root.Lstat(strings.Join(parts[:i+1], "/"))
		if err != nil || i < len(parts)-1 && !info.IsDir() || i == len(parts)-1 && !info.Mode().IsRegular() {
			return nil, originError()
		}
		expected = info
	}
	f, err := o.root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, originError()
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(expected, info) {
		return nil, originError()
	}
	rootStat, rootOK := o.identity.Sys().(*syscall.Stat_t)
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || !rootOK || st.Nlink != 1 || st.Dev != rootStat.Dev {
		return nil, originError()
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, originError()
	}
	after, err := f.Stat()
	if err != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return nil, originError()
	}
	if o.observe != nil {
		o.observe(name, info)
	}
	return data, nil
}

// ConfinedResolution retains the capability used for resolution so schema
// verification cannot accidentally use a different origin or the local reader.
type ConfinedResolution struct {
	Resolution
	origin *Origin
}

func ResolveConfined(origin *Origin, file, name string, host map[string]string) (ConfinedResolution, error) {
	data, err := origin.Read(file, MaxInputBytes)
	if err != nil {
		return ConfinedResolution{}, err
	}
	root, nodes, err := parseInput(file, data, parseTOML, MaxNodes)
	if err != nil {
		return ConfinedResolution{}, err
	}
	m := &Manifest{file: file, bytes: len(data), nodes: nodes}
	if err := m.validate(root); err != nil {
		return ConfinedResolution{}, err
	}
	// Validate all derived paths before any layer or schema is opened. The
	// manifest's initial root-relative name is already checked by Origin.Read.
	for _, env := range m.environments {
		for _, layer := range env.layers {
			if !reviewpath.Valid(layer) {
				return ConfinedResolution{}, originError()
			}
		}
		if env.options.Schema != "" && !reviewpath.Valid(env.options.Schema) {
			return ConfinedResolution{}, originError()
		}
	}
	env, ok := m.environments[name]
	if !ok {
		return ConfinedResolution{}, errors.New("environment is not defined")
	}
	r := confinedResolver{resolver: resolver{manifest: m, host: host, active: make(map[string]bool), bytes: m.bytes, nodes: m.nodes}, origin: origin}
	if err := r.expand(name, 1); err != nil {
		return ConfinedResolution{}, err
	}
	if r.root.Source.Kind == 0 {
		r.root = Value{Kind: Map, Map: make(map[string]Value), Source: Source{Kind: FileSource, File: m.file}}
	}
	return ConfinedResolution{
		Resolution: Resolution{Root: r.root, bytes: r.bytes, nodes: r.nodes, Options: EnvironmentOptions{
			Schema: env.options.Schema, Exports: maps.Clone(env.options.Exports), Inherit: slices.Clone(env.options.Inherit),
		}}, origin: origin,
	}, nil
}

type confinedResolver struct {
	resolver
	origin *Origin
}

func (r *confinedResolver) expand(name string, depth int) error {
	if r.active[name] {
		return errImportCycle
	}
	if depth > MaxImportDepth {
		return errImportDepth
	}
	r.visits++
	if r.visits > MaxEnvironmentVisits {
		return errEnvironmentVisits
	}
	r.active[name] = true
	defer delete(r.active, name)
	env := r.manifest.environments[name]
	for _, imported := range env.imports {
		if err := r.expand(imported, depth+1); err != nil {
			return err
		}
	}
	for _, file := range env.layers {
		if err := r.applyFile(file); err != nil {
			return err
		}
	}
	for _, mapping := range env.host {
		if err := r.applyHost(mapping); err != nil {
			return err
		}
	}
	return nil
}

func (r *confinedResolver) applyFile(file string) error {
	r.layers++
	if r.layers > MaxFileLayers {
		return errFileLayers
	}
	if r.nodes == MaxNodes {
		return errCumulativeNodes
	}
	remaining := MaxResolutionBytes - r.bytes
	data, err := r.origin.Read(file, min(remaining, MaxInputBytes))
	if err != nil {
		return err
	}
	if len(data) > remaining {
		return errCumulativeBytes
	}
	v, nodes, err := parseInput(file, data, parserFor(file), MaxNodes-r.nodes)
	if err != nil {
		return err
	}
	r.bytes += len(data)
	r.nodes += nodes
	if err := markReferences(v, false); err != nil {
		return err
	}
	if r.root.Source.Kind == 0 {
		r.root = v
		return nil
	}
	return merge(&r.root, v)
}

func (res ConfinedResolution) Verify() (Verification, error) {
	if res.origin == nil {
		return Verification{}, originError()
	}
	if res.Options.Schema == "" {
		return Verification{Status: "ok", Schema: "not_configured"}, nil
	}
	remaining := MaxResolutionBytes - res.bytes
	data, err := res.origin.Read(res.Options.Schema, min(remaining, MaxInputBytes))
	if err != nil {
		return Verification{}, err
	}
	if len(data) > remaining || len(data) > MaxInputBytes || !utf8.Valid(data) {
		return Verification{}, errSchemaSyntax
	}
	l := layer{file: res.Options.Schema, nodeLimit: MaxNodes - res.nodes}
	root, err := parseJSONDocument(&l, data, parseSchemaNumber)
	if err != nil {
		return Verification{}, err
	}
	if root.Kind != Map && root.Kind != Bool {
		return Verification{}, errSchemaSyntax
	}
	doc := schemaJSON(root)
	if err := checkSchemaPolicy(doc); err != nil {
		return Verification{}, err
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	loader := &offlineSchemaLoader{}
	compiler.UseLoader(loader)
	if err := compiler.AddResource(schemaLocation, doc); err != nil {
		return Verification{}, errSchemaSyntax
	}
	schema, err := compiler.Compile(schemaLocation)
	if err != nil {
		if loader.blocked {
			return Verification{}, errSchemaExternal
		}
		return Verification{}, errSchemaSyntax
	}
	if !res.Root.WalkTerminalsUntil(func(value Value) bool { return value.Reference == "" }) {
		return Verification{Status: "incomplete", Schema: "incomplete"}, ErrVerificationIncomplete
	}
	if err := validateSchema(schema, res.Root); err != nil {
		return Verification{}, err
	}
	return Verification{Status: "ok", Schema: "validated"}, nil
}
