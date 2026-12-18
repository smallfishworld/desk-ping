package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deskping/nativeagent/internal/provision"
)

func fixture(signed bool, duplicate bool) []byte {
	return fixtureFor("x64", signed, duplicate)
}

func fixtureFor(arch string, signed bool, duplicate bool) []byte {
	data := make([]byte, 512)
	copy(data, "MZ")
	binary.LittleEndian.PutUint32(data[60:], 128)
	copy(data[128:], "PE\x00\x00")
	machine, size, magic, directory := uint16(0x8664), uint16(240), uint16(0x20b), 264
	if arch == "x86" {
		machine, size, magic, directory = 0x014c, 224, 0x010b, 248
	}
	binary.LittleEndian.PutUint16(data[132:], machine)
	binary.LittleEndian.PutUint16(data[148:], size)
	binary.LittleEndian.PutUint16(data[152:], magic)
	binary.LittleEndian.PutUint32(data[directory-4:], 16)
	if signed {
		binary.LittleEndian.PutUint64(data[directory+32:], 1)
	}
	data = append(data, []byte(provision.DefaultSlot)...)
	if duplicate {
		data = append(data, []byte(provision.DefaultSlot)...)
	}
	return append(data, []byte("end")...)
}

func parameters() provision.Parameters {
	return provision.Parameters{Host: "127.0.0.1", Port: 18443, Duration: 8}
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
		{Host: "https://gateway.local", Port: 8443, Duration: 8},
		{Host: "gateway.local", Port: 0, Duration: 8},
		{Host: "192.0.2.10", Port: 8443, Duration: 8},
		{Host: "gateway.local", Port: 8443, Duration: 61},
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

func TestKnownTemplateTrustEnrollmentBothArchitectures(t *testing.T) {
	oldX86, oldX64 := compatibleX86, compatibleX64
	defer func() { compatibleX86, compatibleX64 = oldX86, oldX64 }()
	for _, arch := range []string{"x86", "x64"} {
		t.Run(arch, func(t *testing.T) {
			template := fixtureFor(arch, false, false)
			hash := fmt.Sprintf("%x", sha256.Sum256(template))
			compatibleX86, compatibleX64 = "", ""
			if arch == "x86" {
				compatibleX86 = hash
			} else {
				compatibleX64 = hash
			}
			start := bytes.Index(template, []byte(provision.DefaultSlot))
			end := start + len(provision.DefaultSlot)
			for _, params := range []provision.Parameters{
				parameters(),
				{Host: "gateway.internal", Port: 8443, Duration: 8, TrustCode: "DP1." + strings.Repeat("A", 43) + ".0"},
				{Port: 8443, Duration: 8, TrustCode: "DP1." + strings.Repeat("A", 43) + ".49321"},
			} {
				got, err := patchTemplate(template, params)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got[:start], template[:start]) || !bytes.Equal(got[end:], template[end:]) {
					t.Fatal("code changed outside the v3 configuration slot")
				}
				if decoded, present, err := provision.Decode(string(got[start:end])); err != nil || !present || decoded != params {
					t.Fatalf("unexpected embedded parameters %v, %t, %v", decoded, present, err)
				}
			}
			bad := parameters()
			bad.TrustCode = "DP1." + strings.Repeat("A", 43) + ".00"
			if _, err := patchTemplate(template, bad); err == nil {
				t.Fatal("malformed DP1 code produced an executable")
			}
		})
	}
}
