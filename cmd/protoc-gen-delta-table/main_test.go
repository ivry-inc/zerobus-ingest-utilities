package main

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bufbuild/protocompile"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/pluginpb"
)

func TestGenerate(t *testing.T) {
	inputs, err := filepath.Glob("testdata/*.proto")
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range inputs {
		name := strings.TrimSuffix(filepath.Base(input), ".proto")
		t.Run(name, func(t *testing.T) {
			resp := generate(request(t, filepath.Base(input)))
			got := map[string]string{}
			if resp.Error != nil {
				got["error.txt"] = resp.GetError() + "\n"
			}
			for _, f := range resp.GetFile() {
				got[f.GetName()] = f.GetContent()
			}
			dir := filepath.Join("testdata", "golden", name)
			if os.Getenv("UPDATE_GOLDEN") != "" {
				if err := os.RemoveAll(dir); err != nil {
					t.Fatal(err)
				}
				for path, content := range got {
					p := filepath.Join(dir, path)
					if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			want := map[string]string{}
			err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				b, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				rel, err := filepath.Rel(dir, p)
				want[filepath.ToSlash(rel)] = string(b)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			for path, w := range want {
				if g, ok := got[path]; !ok {
					t.Errorf("missing %s", path)
				} else if g != w {
					t.Errorf("%s:\ngot:\n%s\nwant:\n%s", path, g, w)
				}
			}
			for path := range got {
				if _, ok := want[path]; !ok {
					t.Errorf("unexpected %s", path)
				}
			}
		})
	}
}

func request(t *testing.T, file string) *pluginpb.CodeGeneratorRequest {
	t.Helper()
	c := protocompile.Compiler{
		Resolver: protocompile.WithStandardImports(&protocompile.SourceResolver{
			ImportPaths: []string{"testdata", "../../proto"},
		}),
		SourceInfoMode: protocompile.SourceInfoStandard,
	}
	files, err := c.Compile(context.Background(), file)
	if err != nil {
		t.Fatal(err)
	}
	req := &pluginpb.CodeGeneratorRequest{FileToGenerate: []string{file}}
	seen := map[string]bool{}
	var add func(protoreflect.FileDescriptor)
	add = func(fd protoreflect.FileDescriptor) {
		if seen[fd.Path()] {
			return
		}
		seen[fd.Path()] = true
		imports := fd.Imports()
		for i := range imports.Len() {
			add(imports.Get(i).FileDescriptor)
		}
		req.ProtoFile = append(req.ProtoFile, protodesc.ToFileDescriptorProto(fd))
	}
	add(files[0])
	return req
}
