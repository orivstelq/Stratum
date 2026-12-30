package config

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestTOMLBatchBoundaries(t *testing.T) {
	var prefix strings.Builder
	for i := range 127 {
		fmt.Fprintf(&prefix, "key%d = %d\r\n", i, i)
	}
	prefix.WriteString("last = \"\"\"multi\nline\"\"\" # comment\r\n")
	for _, tail := range []string{
		"  'été.x' = [{a = 1.5}, {a = 2}]\n'' = true",
		"'' = 9223372036854775807",
		"a.b = 1\na.c = 2",
		"[table]\nkey0 = 2",
		"[[items]]\nkey0 = 2",
		"key0 = 2", "\"key\\u0030\" = 2", "last = 1", "key0.x = 1",
		"n = {a=1,a=2}", "n = 9223372036854775808", "x = 1\nx = 2",
	} {
		data := []byte(prefix.String() + tail)
		var raw map[string]any
		wantErr := toml.Unmarshal(data, &raw)
		got, err := Parse("test.toml", data)
		if (err != nil) != (wantErr != nil) {
			t.Fatalf("tail %q: %v vs decoder %v", tail, err, wantErr)
		}
		if err == nil {
			want, e := tomlValue(&layer{file: "test.toml", nodeLimit: MaxNodes}, raw, nil, false, 1)
			if e != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("decoded tree mismatch for %q", tail)
			}
		}
	}
	data := []byte(prefix.String() + "x=1")
	if _, _, err := parseInput("test.toml", data, parseTOML, 129); !errors.Is(err, errCumulativeNodes) {
		t.Fatal(err)
	}
	if _, n, err := parseInput("test.toml", data, parseTOML, 130); err != nil || n != 130 {
		t.Fatal(n, err)
	}
	if _, err := Parse("test.toml", []byte(prefix.String()+"x=1e-999")); !errors.Is(err, errNumber) {
		t.Fatal(err)
	}
}

func TestHistoryOwnsContainers(t *testing.T) {
	var root Value
	for i := range MaxFileLayers {
		layer, err := Parse(fmt.Sprintf("%d.json", i), []byte(fmt.Sprintf(`{"a/b~":[{"n":[%d]}],"empty":{}}`, i)))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			root = layer
		} else if err := merge(&root, layer); err != nil {
			t.Fatal(err)
		}
	}
	v := root.Map["a/b~"]
	history := v.History()
	if len(history) != MaxFileLayers {
		t.Fatal(len(history))
	}
	for i, h := range history {
		if h.Source.Pointer() != "/a~1b~0" || h.Source.File != fmt.Sprintf("%d.json", i) || h.Array[0].Map["n"].Array[0].Int != int64(i) {
			t.Fatal(i)
		}
		h.Array[0].Map["n"].Array[0].Int = -1
		delete(h.Array[0].Map, "n")
	}
	for i, h := range v.History() {
		if h.Array[0].Map["n"].Array[0].Int != int64(i) {
			t.Fatal(i)
		}
	}
	empty := root.Map["empty"]
	empty.History()[MaxFileLayers-1].Map["x"] = Value{}
	if len(empty.Map) != 0 {
		t.Fatal("aliased empty map")
	}
}
