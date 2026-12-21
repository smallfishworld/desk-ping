package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"deskping/nativeagent/internal/provision"
)

// Only the paired official CI templates are accepted. Values are injected by the builder.
var compatibleX86 string
var compatibleX64 string

const maxTemplateSize = 32 << 20

func templateArchitecture(data []byte) (string, error) {
	invalid := errors.New("请选择同批 DeskPing 通用版 EXE")
	if len(data) < 64 || !bytes.Equal(data[:2], []byte("MZ")) {
		return "", invalid
	}
	offset := uint64(binary.LittleEndian.Uint32(data[60:64]))
	if offset+24 > uint64(len(data)) || !bytes.Equal(data[offset:offset+4], []byte("PE\x00\x00")) {
		return "", invalid
	}
	machine := binary.LittleEndian.Uint16(data[offset+4:])
	size := uint64(binary.LittleEndian.Uint16(data[offset+20:]))
	start := offset + 24
	if size < 2 || start+size > uint64(len(data)) {
		return "", invalid
	}
	magic := binary.LittleEndian.Uint16(data[start:])
	var arch string
	var directories uint64
	switch {
	case machine == 0x014c && magic == 0x010b:
		arch, directories = "x86", 96
	case machine == 0x8664 && magic == 0x020b:
		arch, directories = "x64", 112
	default:
		return "", invalid
	}
	if size < directories+40 || binary.LittleEndian.Uint32(data[start+directories-4:]) < 5 {
		return "", invalid
	}
	signature := data[start+directories+32 : start+directories+40]
	if binary.LittleEndian.Uint64(signature) != 0 {
		return "", errors.New("不支持已签名模板，请用同批未签名通用版，配置后再按要求签名")
	}
	return arch, nil
}

func patchTemplate(data []byte, params provision.Parameters) ([]byte, error) {
	arch, err := templateArchitecture(data)
	if err != nil {
		return nil, err
	}
	known := compatibleX86
	if arch == "x64" {
		known = compatibleX64
	}
	digest := sha256.Sum256(data)
	if known == "" || !strings.EqualFold(hex.EncodeToString(digest[:]), known) {
		return nil, errors.New("模板校验不匹配：请选同批未配置的 DeskPingNative.exe，不可使用已配置的 EXE")
	}
	empty := []byte(provision.DefaultSlot)
	offset := bytes.Index(data, empty)
	if offset < 0 || bytes.Index(data[offset+len(empty):], empty) >= 0 {
		return nil, errors.New("没有找到唯一的预留配置区")
	}
	slot, err := provision.Encode(params)
	if err != nil {
		return nil, err
	}
	if len(slot) != len(empty) {
		return nil, errors.New("内部配置长度不符")
	}
	result := bytes.Clone(data)
	copy(result[offset:offset+len(empty)], slot)
	return result, nil
}

func generate(source, target string, params provision.Parameters) (string, error) {
	source, target = strings.TrimSpace(source), strings.TrimSpace(target)
	if !strings.EqualFold(filepath.Ext(source), ".exe") || !strings.EqualFold(filepath.Ext(target), ".exe") {
		return "", errors.New("输入模板和新文件必须以 .exe 结尾")
	}
	if _, err := params.Validate(); err != nil {
		return "", err
	}
	input, err := os.Open(source)
	if err != nil {
		return "", fmt.Errorf("无法打开输入模板：%w", err)
	}
	info, err := input.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxTemplateSize {
		input.Close()
		return "", errors.New("输入必须是普通 DeskPing EXE 文件")
	}
	data, err := io.ReadAll(io.LimitReader(input, maxTemplateSize+1))
	input.Close()
	if err != nil || len(data) > maxTemplateSize {
		return "", errors.New("无法完整读取输入模板")
	}
	result, err := patchTemplate(data, params)
	if err != nil {
		return "", err
	}
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0755)
	if err != nil {
		return "", fmt.Errorf("无法创建新文件（不覆盖已存在文件）：%w", err)
	}
	ok := false
	defer func() {
		if !ok {
			os.Remove(target)
		}
	}()
	_, writeErr := out.Write(result)
	if writeErr == nil {
		writeErr = out.Sync()
	}
	if closeErr := out.Close(); writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		return "", fmt.Errorf("写入失败：%w", writeErr)
	}
	ok = true
	sum := sha256.Sum256(result)
	return hex.EncodeToString(sum[:]), nil
}

func main() {
	if len(os.Args) == 1 {
		showGUI()
		return
	}
	flags := flag.NewFlagSet("DeskPingConfigurator", flag.ExitOnError)
	source := flags.String("input", "", "matching generic DeskPingNative.exe")
	target := flags.String("output", "", "new output .exe; cannot overwrite")
	params := provision.Parameters{}
	flags.StringVar(&params.Host, "host", "", "gateway hostname or IP (optional when trust code enables discovery)")
	flags.IntVar(&params.Port, "port", 3303, "gateway HTTP port")
	flags.StringVar(&params.TrustCode, "trust-code", "", "optional DP1 trust code obtained through a trusted channel")
	flags.IntVar(&params.Duration, "duration", 60, "popup seconds (3–60)")
	flags.BoolVar(&params.Sound, "sound", false, "enable notification sounds by default")
	consent := flags.Bool("allow-plaintext", false, "explicitly confirm unencrypted HTTP/WS for a trusted LAN")
	discover := flags.Bool("discover", false, "probe local LAN for DeskPing gateways and print IP/hostname")
	if err := flags.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "unexpected positional arguments")
		os.Exit(2)
	}
	if *discover {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		gws, err := provision.DiscoverGateways(ctx, params.Port, params.TrustCode)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if len(gws) == 0 {
			fmt.Fprintln(os.Stderr, "未在局域网探测到 DeskPing 网关")
			os.Exit(1)
		}
		for _, gw := range gws {
			fmt.Printf("%s\t%s\t%d\t%s\n", gw.IP, gw.Hostname, gw.Port, gw.Source)
		}
		return
	}
	if !*consent {
		fmt.Fprintln(os.Stderr, "选用未加密的内网 HTTP 时须加 --allow-plaintext，且不要在不可信网络中使用。")
		os.Exit(2)
	}
	digest, err := generate(*source, *target, params)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("%s  %s\n", digest, *target)
}
