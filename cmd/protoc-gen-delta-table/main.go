// Command protoc-gen-delta-table writes the Delta table columns of every (zerobus.table) message as JSON.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"

	"github.com/ivry-inc/zerobus-ingest-utilities/internal/delta"
)

func main() {
	in, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	req := &pluginpb.CodeGeneratorRequest{}
	if err := proto.Unmarshal(in, req); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	out, err := proto.Marshal(generate(req))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if _, err := os.Stdout.Write(out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type column struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Comment  string `json:"comment"`
	Nullable bool   `json:"nullable"`
}

func generate(req *pluginpb.CodeGeneratorRequest) *pluginpb.CodeGeneratorResponse {
	resp := &pluginpb.CodeGeneratorResponse{
		SupportedFeatures: proto.Uint64(uint64(pluginpb.CodeGeneratorResponse_FEATURE_PROTO3_OPTIONAL | pluginpb.CodeGeneratorResponse_FEATURE_SUPPORTS_EDITIONS)),
		MinimumEdition:    proto.Int32(int32(descriptorpb.Edition_EDITION_PROTO2)),
		MaximumEdition:    proto.Int32(int32(descriptorpb.Edition_EDITION_2023)),
	}
	files, err := run(req)
	if err != nil {
		resp.Error = proto.String(err.Error())
		return resp
	}
	resp.File = files
	return resp
}

func run(req *pluginpb.CodeGeneratorRequest) ([]*pluginpb.CodeGeneratorResponse_File, error) {
	reg, err := protodesc.NewFiles(&descriptorpb.FileDescriptorSet{File: req.GetProtoFile()})
	if err != nil {
		return nil, err
	}
	var files []*pluginpb.CodeGeneratorResponse_File
	var problems []string
	var visit func(protoreflect.MessageDescriptors) error
	visit = func(mds protoreflect.MessageDescriptors) error {
		for i := range mds.Len() {
			md := mds.Get(i)
			if err := visit(md.Messages()); err != nil {
				return err
			}
			if !delta.IsTable(md) {
				continue
			}
			cols, violations := delta.Columns(md)
			for _, v := range violations {
				problems = append(problems, fmt.Sprintf("%s: %s: %s", position(v.Descriptor), v.Rule, v.Message))
			}
			out := make([]column, len(cols))
			for j, c := range cols {
				out[j] = column(c)
			}
			var b strings.Builder
			enc := json.NewEncoder(&b)
			enc.SetEscapeHTML(false)
			enc.SetIndent("", "  ")
			if err := enc.Encode(out); err != nil {
				return err
			}
			pkg := string(md.ParentFile().Package())
			name := strings.TrimPrefix(string(md.FullName()), pkg+".")
			files = append(files, &pluginpb.CodeGeneratorResponse_File{
				Name:    proto.String(path.Join(strings.ReplaceAll(pkg, ".", "/"), name+".columns.json")),
				Content: proto.String(b.String()),
			})
		}
		return nil
	}
	for _, file := range req.GetFileToGenerate() {
		fd, err := reg.FindFileByPath(file)
		if err != nil {
			return nil, err
		}
		if err := visit(fd.Messages()); err != nil {
			return nil, err
		}
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("messages cannot be ingested by Zerobus:\n%s", strings.Join(problems, "\n"))
	}
	return files, nil
}

func position(d protoreflect.Descriptor) string {
	loc := d.ParentFile().SourceLocations().ByDescriptor(d)
	return fmt.Sprintf("%s:%d:%d", d.ParentFile().Path(), loc.StartLine+1, loc.StartColumn+1)
}
