package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The loadgen repeats the runner's wire structs (cmd/webkit-runner is package main, so it cannot be imported). Every
// JSON field name it sends or reads must still exist in the real runner's wire structs, so a protocol change in the
// runner fails here instead of showing up as a wave of rejections in a load run.
func TestWireFieldsExistInRunnerSource(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "webkit-runner", "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("runner sources not found: %v", err)
	}
	var src strings.Builder
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src.Write(b)
	}
	for _, typ := range []reflect.Type{reflect.TypeOf(attemptRef{}), reflect.TypeOf(binding{}), reflect.TypeOf(assignment{}),
		reflect.TypeOf(leaseReply{}), reflect.TypeOf(resultReport{})} {
		var walk func(reflect.Type)
		walk = func(rt reflect.Type) {
			for i := 0; i < rt.NumField(); i++ {
				f := rt.Field(i)
				if f.Anonymous {
					walk(f.Type)
					continue
				}
				name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
				if name == "" || name == "-" {
					continue
				}
				// The whole name must match: up to the closing quote or the option separator.
				if !strings.Contains(src.String(), `json:"`+name+`"`) && !strings.Contains(src.String(), `json:"`+name+`,`) {
					t.Errorf("%s.%s: json field %q is not in the runner's wire structs", typ.Name(), f.Name, name)
				}
			}
		}
		walk(typ)
	}
}
