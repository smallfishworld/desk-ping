package provision

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"strconv"
	"strings"
	"testing"
)

func TestParseTrustCode(t *testing.T) {
	key := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0x37}, ed25519.SeedSize)).Public().(ed25519.PublicKey)
	encoded := base64.RawURLEncoding.EncodeToString(key)
	if got, port, err := ParseTrustCode(""); got != nil || port != 0 || err != nil {
		t.Fatalf("empty enrollment must be optional: %v, %d, %v", got, port, err)
	}
	for _, port := range []int{0, 1, 49321, 65535} {
		got, actual, err := ParseTrustCode("DP1." + encoded + "." + strconv.Itoa(port))
		if err != nil || !bytes.Equal(got, key) || actual != port {
			t.Fatalf("canonical enrollment with port %d failed: %d, %v", port, actual, err)
		}
	}
	prefix := "DP1." + encoded + "."
	for _, invalid := range []string{
		" " + prefix + "1", prefix + "1 ", "DP2." + encoded + ".1", prefix, prefix + "-1",
		prefix + "+1", prefix + "00", prefix + "049321", prefix + "65536", prefix + "1.2",
		prefix + "1\n", "DP1." + encoded + "=.1", "DP1." + encoded[:42] + ".1",
		"DP1." + strings.Repeat("A", 42) + "B.1", // Non-zero padding bits in unpadded base64url.
		"DP1." + encoded[:42] + "+.1", "DP1." + encoded[:42] + "/.1",
	} {
		if got, port, err := ParseTrustCode(invalid); got != nil || port != 0 || err == nil {
			t.Fatalf("accepted noncanonical enrollment %q", invalid)
		}
	}
}

func TestEncodeDiscoveryOnlyOrManual(t *testing.T) {
	code := "DP1." + strings.Repeat("A", 43) + "."
	for _, p := range []Parameters{
		{Host: "gateway.internal", Port: 8443, Duration: 8},
		{Host: "192.168.7.4", Port: 8443, Duration: 8, TrustCode: code + "0"},
		{Host: "gateway.internal", Port: 8443, Duration: 8, TrustCode: code + "49321"},
		{Port: 8443, Duration: 8, TrustCode: code + "49321"},
	} {
		baked, err := Encode(p)
		if err != nil {
			t.Fatal(err)
		}
		if got, configured, err := Decode(baked); err != nil || !configured || got != p {
			t.Fatalf("bad enrollment round trip: %v, %t, %v", got, configured, err)
		}
	}
	for _, p := range []Parameters{
		{Port: 8443, Duration: 8},
		{Port: 8443, Duration: 8, TrustCode: code + "0"},
		{Host: "gateway.internal", Port: 8443, Duration: 8, TrustCode: code + "00"},
		{Host: "https://gateway.internal", Port: 8443, Duration: 8, TrustCode: code + "49321"},
		{Host: "192.0.2.1", Port: 8443, Duration: 8, TrustCode: code + "49321"},
		{Port: 0, Duration: 8, TrustCode: code + "49321"},
	} {
		if _, err := Encode(p); err == nil {
			t.Fatalf("accepted invalid configuration: %+v", p)
		}
	}
	if _, configured, err := Decode(DefaultSlot); err != nil || configured {
		t.Fatalf("blank template is not an enrollment: %t, %v", configured, err)
	}
	if _, _, err := Decode(strings.Replace(DefaultSlot, Header, "DeskPingNative:OfflineDefaults:2:", 1)); err == nil {
		t.Fatal("accepted a v2 slot as a v3 template")
	}
}
