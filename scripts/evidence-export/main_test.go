package main

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"testing"
)

func TestEvidenceArchiveValidation(t *testing.T) {
	makeBundle := func(corrupt bool, extra bool) []byte {
		var out bytes.Buffer
		tw := tar.NewWriter(&out)
		m := manifest{Version: 1, Instance: "instance", Observation: "O1"}
		names := []string{"hierarchy.xml", "capture.json", "public-tree.json", "source.json", "context-source.json", "compact-tree.json"}
		for _, name := range names {
			h := sha256.Sum256([]byte("{}"))
			m.Members = append(m.Members, struct {
				Name string `json:"name"`
				Size int64  `json:"size"`
				Hash string `json:"sha256"`
			}{name, 2, hex.EncodeToString(h[:])})
		}
		data, _ := json.Marshal(m)
		tw.WriteHeader(&tar.Header{Name: "manifest.json", Size: int64(len(data)), Mode: 0600})
		tw.Write(data)
		for _, name := range names {
			tw.WriteHeader(&tar.Header{Name: name, Size: 2, Mode: 0600})
			if corrupt && name == "hierarchy.xml" {
				tw.Write([]byte("xx"))
			} else {
				tw.Write([]byte("{}"))
			}
		}
		tw.Close()
		if extra {
			out.Write(make([]byte, 512))
		}
		return out.Bytes()
	}
	valid := makeBundle(false, false)
	if err := validateTAR(valid, "instance", "O1"); err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{makeBundle(true, false), makeBundle(false, true), valid[:len(valid)-512]} {
		if validateTAR(data, "instance", "O1") == nil {
			t.Fatal("damaged archive accepted")
		}
	}
	if validateTAR(valid, "another-instance", "O1") == nil || validateTAR(valid, "instance", "O2") == nil {
		t.Fatal("foreign archive accepted")
	}
}
