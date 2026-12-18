package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"deskping/nativeagent/internal/provision"
)

func fixture(signed bool, duplicate bool) []byte {
	data := make([]byte, 512)
	copy(data, "MZ")
	binary.LittleEndian.PutUint32(data[60:], 128)
	copy(data[128:], "PE\x00\x00")
	binary.LittleEndian.PutUint16(data[132:], 0x8664)
	binary.LittleEndian.PutUint16(data[148:], 240)
	binary.LittleEndian.PutUint16(data[152:], 0x20b)
	binary.LittleEndian.PutUint32(data[260:], 16)
	if signed {
		binary.LittleEndian.PutUint64(data[296:], 1)
	}
	data = append(data, []byte(provision.DefaultSlot)...)
	if duplicate {
		data = append(data, []byte(provision.DefaultSlot)...)
	}
	return append(data, []byte("end")...)
}

func parameters() provision.Parameters {
	return provision.Parameters{Host: "127.0.0.1", Port: 18443, Fingerprint: fmt.Sprintf("%064x", 1), Duration: 8, Managed: true, Transport: "https"}
}

func TestPatchOnlyReservedRegion(t *testing.T) {
	data := fixture(false, false)
	compatibleX64 = fmt.Sprintf("%x", sha256.Sum256(data))
	out, err := patchTemplate(data, parameters())
	if err != nil {
		t.Fatal(err)
	}
	pos := bytes.Index(data, []byte(provision.DefaultSlot))
	end := pos + len(provision.DefaultSlot)
	if !bytes.Equal(data[:pos], out[:pos]) || !bytes.Equal(data[end:], out[end:]) {
		t.Fatal("patch changed outside its reserved region")
	}
	got, has, err := provision.Decode(string(out[pos:end]))
	if err != nil || !has || got != parameters() {
		t.Fatalf("%v %v %v", got, has, err)
	}
	if _, err := patchTemplate(out, parameters()); err == nil {
		t.Fatal("reconfiguring output should fail")
	}
}

func TestRefuseSignedUnknownAndDuplicate(t *testing.T) {
	for _, f := range []struct {
		input []byte
		match bool
	}{
		{fixture(true, false), true}, {fixture(false, false), false}, {fixture(false, true), true}, {[]byte("another file"), false},
	} {
		compatibleX64 = ""
		if f.match {
			compatibleX64 = fmt.Sprintf("%x", sha256.Sum256(f.input))
		}
		if _, err := patchTemplate(f.input, parameters()); err == nil {
			t.Fatal("invalid template accepted")
		}
	}
}

func TestPreserveFiles(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "generic template.exe")
	output := filepath.Join(dir, "my output.exe")
	data := fixture(false, false)
	compatibleX64 = fmt.Sprintf("%x", sha256.Sum256(data))
	if err := os.WriteFile(input, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := generate(input, input, parameters()); err == nil {
		t.Fatal("overwrote input")
	}
	for _, bad := range []provision.Parameters{
		{Host: "https://gateway.local", Port: 8443, Fingerprint: parameters().Fingerprint, Duration: 8},
		{Host: "gateway.local", Port: 0, Fingerprint: parameters().Fingerprint, Duration: 8},
		{Host: "gateway.local", Port: 8443, Fingerprint: "short", Duration: 8},
		{Host: "gateway.local", Port: 8443, Fingerprint: parameters().Fingerprint, Duration: 61},
	} {
		if _, err := generate(input, output, bad); err == nil {
			t.Fatal("bad parameters accepted")
		}
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatal("invalid operation left output")
	}
	if _, err := generate(input, output, parameters()); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := generate(input, output, parameters()); err == nil {
		t.Fatal("overwrote output")
	}
	after, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("modified prior output")
	}
	inputAfter, err := os.ReadFile(input)
	if err != nil || !bytes.Equal(data, inputAfter) {
		t.Fatal("modified template")
	}
}
