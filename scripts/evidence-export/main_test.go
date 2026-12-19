package main

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestEvidenceArchiveValidation(t *testing.T) {
	makeBundle := func(corrupt bool, extra bool, proof string) []byte {
		var out bytes.Buffer
		tw := tar.NewWriter(&out)
		m := manifest{Version: 1, Contract: protocol.ContractVersion, Compressed: new(bool), MaxDepth: 50, Instance: "instance", Observation: "O1"}
		names := []string{"hierarchy.xml", "capture.json", "public-tree.json", "source.json", "context-source.json", "compact-tree.json"}
		values := make(map[string][]byte)
		for _, name := range names {
			value := []byte("{}")
			if name == "capture.json" {
				value = []byte(`{"Root":0,"Nodes":[{"Index":0,"Parent":-1}],"TapProofs":["` + proof + `"]}`)
			}
			values[name] = value
			h := sha256.Sum256(value)
			m.Members = append(m.Members, struct {
				Name string `json:"name"`
				Size int64  `json:"size"`
				Hash string `json:"sha256"`
			}{name, int64(len(value)), hex.EncodeToString(h[:])})
		}
		data, _ := json.Marshal(m)
		tw.WriteHeader(&tar.Header{Name: "manifest.json", Size: int64(len(data)), Mode: 0600})
		tw.Write(data)
		for _, name := range names {
			tw.WriteHeader(&tar.Header{Name: name, Size: int64(len(values[name])), Mode: 0600})
			if corrupt && name == "hierarchy.xml" {
				tw.Write([]byte("xx"))
			} else {
				tw.Write(values[name])
			}
		}
		tw.Close()
		if extra {
			out.Write(make([]byte, 512))
		}
		return out.Bytes()
	}
	valid := makeBundle(false, false, "none")
	if err := validateTAR(valid, "instance", "O1"); err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{makeBundle(true, false, "none"), makeBundle(false, true, "none"), makeBundle(false, false, "inferred_I"), valid[:len(valid)-512], bytes.Replace(valid, []byte(`"compressed":false`), []byte(`"compressed":true `), 1), bytes.Replace(valid, []byte(`"max_depth":50`), []byte(`"max_depth":49`), 1)} {
		if validateTAR(data, "instance", "O1") == nil {
			t.Fatal("damaged archive accepted")
		}
	}
	if validateTAR(valid, "another-instance", "O1") == nil || validateTAR(valid, "instance", "O2") == nil {
		t.Fatal("foreign archive accepted")
	}
}
