package main

// steamless.go — SteamStub DRM 脱壳器（1:1 移植自 steamless.py）。
//
// 还原 steamless.py 的全部功能：解析 PE、识别并剥离各版本 SteamStub
// (1.0 / 2.0 / 2.1 / 3.0 x86/x64 / 3.1 x86/x64) 以及 DSS Protector 外层包装，
// 还原原始 OEP、解密代码段、移除 .bind 节，最终得到可「免 Steam 启动」的 exe。
//
// 说明：原 Python 版对 v2.0 / v2.1 依赖 capstone 反汇编，本移植用内置的
// 轻量 x86-32 指令扫描器（scanMovImm）等价实现，无需 CGO / capstone 依赖。

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ── 常量（与 steamless.py 保持一致） ────────────────────────────────────────

const (
	imageDosHeaderSize        = 64
	imageFileHeaderSize       = 20
	imageOptionalHeader32Size = 224
	imageOptionalHeader64Size = 240
	imageNtHeaders32Size      = 4 + imageFileHeaderSize + imageOptionalHeader32Size
	imageNtHeaders64Size      = 4 + imageFileHeaderSize + imageOptionalHeader64Size
	imageSectionHeaderSize    = 40
	imageTlsDirectory32Size   = 24
	imageTlsDirectory64Size   = 40
	imageFileMachineI386      = 332
	imageFileMachineAmd64     = 34404
	imageNtOptionalHdr32Magic = 267
	imageNtOptionalHdr64Magic = 523
	imageDirectoryEntryTLS    = 9
	steamStubV3_0Signature    = 3235823838
	steamStubV3_1Signature    = 3235823839
	stubFlagNoEncryption      = 4
)

func alignUp(value, alignment uint32) uint32 {
	if alignment == 0 {
		return value
	}
	return (value + alignment - 1) &^ (alignment - 1)
}

// ── 模式匹配 ───────────────────────────────────────────────────────────────

// patternFind 在 buf 中搜索字节模式，?? 表示通配符。返回首个匹配偏移，失败返回 -1。
// start 为可选起始偏移，缺省为 0。
func patternFind(buf []byte, pattern string, start ...int) int {
	s := 0
	if len(start) > 0 {
		s = start[0]
	}
	tokens := strings.Fields(pattern)
	plen := len(tokens)
	if plen == 0 {
		return -1
	}
	mask := make([]bool, plen)
	bytesPat := make([]byte, plen)
	for i, t := range tokens {
		if t == "??" {
			mask[i] = true
			continue
		}
		v, err := strconv.ParseUint(t, 16, 8)
		if err != nil {
			return -1
		}
		bytesPat[i] = byte(v)
	}
	end := len(buf) - plen
	if end < s {
		return -1
	}
	for i := s; i <= end; i++ {
		ok := true
		for j := 0; j < plen; j++ {
			if !mask[j] && buf[i+j] != bytesPat[j] {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}

// steamXor 对 data 进行 Steam 的滚动 XOR 解密。key 为 0 时从数据头部读取。
func steamXor(data []byte, size int, key uint32) uint32 {
	offset := 0
	if key == 0 {
		if size < 4 {
			return 0
		}
		key = binary.LittleEndian.Uint32(data[0:4])
		offset = 4
	}
	x := offset
	for x+4 <= size {
		val := binary.LittleEndian.Uint32(data[x : x+4])
		binary.LittleEndian.PutUint32(data[x:x+4], (val^key)&0xFFFFFFFF)
		key = val
		x += 4
	}
	return key
}

// ── XTEA 解密（SteamDRMP 解包） ─────────────────────────────────────────────

func xteaDecryptPass2(keys []uint32, v1, v2 uint32, rounds int) (uint32, uint32) {
	mask := uint32(0xFFFFFFFF)
	delta := uint32(2654435769)
	s := (delta * uint32(rounds)) & mask
	for i := 0; i < rounds; i++ {
		t := ((v1<<4)&mask ^ v1>>5) + v1
		v2 = (v2 - (t ^ s + keys[s>>11&3]&mask)) & mask
		s = (s - delta) & mask
		t = ((v2<<4)&mask ^ v2>>5) + v2
		v1 = (v1 - (t ^ s + keys[s&3]&mask)) & mask
	}
	return v1, v2
}

func xteaDecryptPass1(data []byte, size int, keys []uint32) {
	mask := uint32(0xFFFFFFFF)
	v1 := uint32(0x55555555)
	v2 := uint32(0x55555555)
	x := 0
	for x+8 <= size {
		d1 := binary.LittleEndian.Uint32(data[x : x+4])
		d2 := binary.LittleEndian.Uint32(data[x+4 : x+8])
		r1, r2 := xteaDecryptPass2(keys, d1, d2, 32)
		binary.LittleEndian.PutUint32(data[x:x+4], (r1^v1)&mask)
		binary.LittleEndian.PutUint32(data[x+4:x+8], (r2^v2)&mask)
		v1 = d1
		v2 = d2
		x += 8
	}
}

// ── AES 辅助（SteamStub v3 代码段解密） ─────────────────────────────────────

type aesHelper struct {
	key []byte
	iv  []byte
}

func (a *aesHelper) rebuildIV() {
	a.iv = aesECBDecrypt(a.key, a.iv)
}

func (a *aesHelper) decrypt(data []byte) []byte {
	return aesCBCDecryptGo(a.key, a.iv, data)
}

// aesECBDecrypt 用 key 对 data 逐 16 字节块做 AES-ECB 解密。
func aesECBDecrypt(key, data []byte) []byte {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	out := make([]byte, len(data))
	for i := 0; i+16 <= len(data); i += 16 {
		block.Decrypt(out[i:i+16], data[i:i+16])
	}
	return out
}

// aesCBCDecryptGo 用 key/iv 对 data 做 AES-CBC 解密（不做去填充）。
func aesCBCDecryptGo(key, iv, data []byte) []byte {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	if len(data)%aes.BlockSize != 0 {
		return nil
	}
	mode := cipher.NewCBCDecrypter(block, iv)
	out := make([]byte, len(data))
	mode.CryptBlocks(out, data)
	return out
}

// ── PE 结构 ────────────────────────────────────────────────────────────────

type peSection struct {
	name                 string
	virtualSize          uint32
	virtualAddress       uint32
	sizeOfRawData        uint32
	pointerToRawData     uint32
	pointerToRelocations uint32
	pointerToLinenumbers uint32
	numberOfRelocations  uint16
	numberOfLinenumbers  uint16
	characteristics      uint32
	raw                  []byte
}

func (s *peSection) pack() []byte {
	nameBytes := make([]byte, 8)
	copy(nameBytes, s.name)
	out, err := binary.Append(nil, binary.LittleEndian, struct {
		Name                 [8]byte
		VirtualSize          uint32
		VirtualAddress       uint32
		SizeOfRawData        uint32
		PointerToRawData     uint32
		PointerToRelocations uint32
		PointerToLinenumbers uint32
		NumberOfRelocations  uint16
		NumberOfLinenumbers  uint16
		Characteristics      uint32
	}{
		Name:                 [8]byte(nameBytes),
		VirtualSize:          s.virtualSize,
		VirtualAddress:       s.virtualAddress,
		SizeOfRawData:        s.sizeOfRawData,
		PointerToRawData:     s.pointerToRawData,
		PointerToRelocations: s.pointerToRelocations,
		PointerToLinenumbers: s.pointerToLinenumbers,
		NumberOfRelocations:  s.numberOfRelocations,
		NumberOfLinenumbers:  s.numberOfLinenumbers,
		Characteristics:      s.characteristics,
	})
	if err != nil {
		// 回退：手动按小端拼接
		buf := make([]byte, 40)
		copy(buf[0:8], nameBytes)
		binary.LittleEndian.PutUint32(buf[8:12], s.virtualSize)
		binary.LittleEndian.PutUint32(buf[12:16], s.virtualAddress)
		binary.LittleEndian.PutUint32(buf[16:20], s.sizeOfRawData)
		binary.LittleEndian.PutUint32(buf[20:24], s.pointerToRawData)
		binary.LittleEndian.PutUint32(buf[24:28], s.pointerToRelocations)
		binary.LittleEndian.PutUint32(buf[28:32], s.pointerToLinenumbers)
		binary.LittleEndian.PutUint16(buf[32:34], s.numberOfRelocations)
		binary.LittleEndian.PutUint16(buf[34:36], s.numberOfLinenumbers)
		binary.LittleEndian.PutUint32(buf[36:40], s.characteristics)
		return buf
	}
	return out
}

func (s *peSection) sectionName() string {
	return strings.TrimRight(s.name, "\x00")
}

type peFile struct {
	path              string
	fileData          []byte
	dosHeader         []byte
	dosStubData       []byte
	fileHeaderBytes   []byte
	eLfanew           uint32
	machine           uint16
	numSections       uint16
	sizeOfOptionalHdr uint16
	is64              bool
	optSize           int
	optionalHeader    []byte
	sections          []*peSection
}

func newPEFile(path string) (*peFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	pf := &peFile{path: path, fileData: data}
	if len(data) < imageDosHeaderSize {
		return nil, fmt.Errorf("文件过小")
	}
	pf.dosHeader = data[:imageDosHeaderSize]
	pf.eLfanew = binary.LittleEndian.Uint32(pf.dosHeader[60:64])
	if pf.eLfanew+4 > uint32(len(data)) {
		return nil, fmt.Errorf("非法的 PE 文件")
	}
	sig := binary.LittleEndian.Uint32(data[pf.eLfanew : pf.eLfanew+4])
	if sig != 0x00004550 { // "PE\0\0"
		return nil, fmt.Errorf("非法的 PE 文件（缺少 PE\\0\\0 签名）")
	}
	fileHdrOff := int(pf.eLfanew) + 4
	if fileHdrOff+imageFileHeaderSize > len(data) {
		return nil, fmt.Errorf("文件头越界")
	}
	pf.fileHeaderBytes = data[fileHdrOff : fileHdrOff+imageFileHeaderSize]
	pf.machine = binary.LittleEndian.Uint16(pf.fileHeaderBytes[0:2])
	pf.numSections = binary.LittleEndian.Uint16(pf.fileHeaderBytes[2:4])
	pf.sizeOfOptionalHdr = binary.LittleEndian.Uint16(pf.fileHeaderBytes[16:18])
	optOff := fileHdrOff + imageFileHeaderSize
	if optOff+4 > len(data) {
		return nil, fmt.Errorf("可选头越界")
	}
	magic := binary.LittleEndian.Uint16(data[optOff : optOff+2])
	if magic == imageNtOptionalHdr32Magic {
		pf.is64 = false
		pf.optSize = imageOptionalHeader32Size
	} else if magic == imageNtOptionalHdr64Magic {
		pf.is64 = true
		pf.optSize = imageOptionalHeader64Size
	} else {
		return nil, fmt.Errorf("未知的可选头 magic: 0x%X", magic)
	}
	pf.optionalHeader = data[optOff : optOff+pf.optSize]
	secOff := optOff + int(pf.sizeOfOptionalHdr)
	pf.sections = make([]*peSection, 0, pf.numSections)
	for i := 0; i < int(pf.numSections); i++ {
		off := secOff + i*imageSectionHeaderSize
		if off+imageSectionHeaderSize > len(data) {
			break
		}
		fields := struct {
			Name                 [8]byte
			VirtualSize          uint32
			VirtualAddress       uint32
			SizeOfRawData        uint32
			PointerToRawData     uint32
			PointerToRelocations uint32
			PointerToLinenumbers uint32
			NumberOfRelocations  uint16
			NumberOfLinenumbers  uint16
			Characteristics      uint32
		}{}
		buf := data[off : off+imageSectionHeaderSize]
		fields.Name = [8]byte(buf[0:8])
		fields.VirtualSize = binary.LittleEndian.Uint32(buf[8:12])
		fields.VirtualAddress = binary.LittleEndian.Uint32(buf[12:16])
		fields.SizeOfRawData = binary.LittleEndian.Uint32(buf[16:20])
		fields.PointerToRawData = binary.LittleEndian.Uint32(buf[20:24])
		fields.PointerToRelocations = binary.LittleEndian.Uint32(buf[24:28])
		fields.PointerToLinenumbers = binary.LittleEndian.Uint32(buf[28:32])
		fields.NumberOfRelocations = binary.LittleEndian.Uint16(buf[32:34])
		fields.NumberOfLinenumbers = binary.LittleEndian.Uint16(buf[34:36])
		fields.Characteristics = binary.LittleEndian.Uint32(buf[36:40])
		s := &peSection{
			name:                 strings.TrimRight(string(fields.Name[:]), "\x00"),
			virtualSize:          fields.VirtualSize,
			virtualAddress:       fields.VirtualAddress,
			sizeOfRawData:        fields.SizeOfRawData,
			pointerToRawData:     fields.PointerToRawData,
			pointerToRelocations: fields.PointerToRelocations,
			pointerToLinenumbers: fields.PointerToLinenumbers,
			numberOfRelocations:  fields.NumberOfRelocations,
			numberOfLinenumbers:  fields.NumberOfLinenumbers,
			characteristics:      fields.Characteristics,
		}
		if s.pointerToRawData != 0 && s.sizeOfRawData != 0 {
			end := int(s.pointerToRawData) + int(s.sizeOfRawData)
			if end > len(data) {
				end = len(data)
			}
			s.raw = data[s.pointerToRawData:end]
		}
		pf.sections = append(pf.sections, s)
	}
	return pf, nil
}

// getU32 读取可选头中指定偏移的 uint32。
func (pf *peFile) getU32(off int) uint32 {
	return binary.LittleEndian.Uint32(pf.optionalHeader[off : off+4])
}

func (pf *peFile) setU32(off int, val uint32) {
	binary.LittleEndian.PutUint32(pf.optionalHeader[off:off+4], val&0xFFFFFFFF)
}

func (pf *peFile) getU64(off int) uint64 {
	return binary.LittleEndian.Uint64(pf.optionalHeader[off : off+8])
}

func (pf *peFile) setU64(off int, val uint64) {
	binary.LittleEndian.PutUint64(pf.optionalHeader[off:off+8], val)
}

func (pf *peFile) addressOfEntryPoint() uint32 {
	return pf.getU32(16)
}

func (pf *peFile) setAddressOfEntryPoint(v uint32) {
	pf.setU32(16, v)
}

func (pf *peFile) imageBase() uint64 {
	if pf.is64 {
		return pf.getU64(24)
	}
	return uint64(pf.getU32(28))
}

func (pf *peFile) setImageBase(v uint64) {
	if pf.is64 {
		pf.setU64(24, v)
	} else {
		pf.setU32(28, uint32(v))
	}
}

func (pf *peFile) sectionAlignment() uint32 { return pf.getU32(32) }
func (pf *peFile) fileAlignment() uint32    { return pf.getU32(36) }

func (pf *peFile) sizeOfImage() uint32 { return pf.getU32(56) }
func (pf *peFile) setSizeOfImage(v uint32) {
	pf.setU32(56, v)
}

func (pf *peFile) checksum() uint32 { return pf.getU32(64) }
func (pf *peFile) setChecksum(v uint32) {
	pf.setU32(64, v)
}

func (pf *peFile) numberOfRvaAndSizes() uint32 {
	if pf.is64 {
		return pf.getU32(108)
	}
	return pf.getU32(92)
}

func (pf *peFile) dataDirectory(index int) (uint32, uint32) {
	base := 112
	if !pf.is64 {
		base = 96
	}
	base += index * 8
	va := binary.LittleEndian.Uint32(pf.optionalHeader[base : base+4])
	sz := binary.LittleEndian.Uint32(pf.optionalHeader[base+4 : base+8])
	return va, sz
}

func (pf *peFile) setDataDirectory(index int, va, size uint32) {
	base := 112
	if !pf.is64 {
		base = 96
	}
	base += index * 8
	binary.LittleEndian.PutUint32(pf.optionalHeader[base:base+4], va&0xFFFFFFFF)
	binary.LittleEndian.PutUint32(pf.optionalHeader[base+4:base+8], size&0xFFFFFFFF)
}

func (pf *peFile) getSectionByName(name string) *peSection {
	target := name
	for _, s := range pf.sections {
		if s.name == target {
			return s
		}
	}
	return nil
}

func (pf *peFile) getOwnerSection(rva uint32) *peSection {
	for _, s := range pf.sections {
		size := s.virtualSize
		if size < s.sizeOfRawData {
			size = s.sizeOfRawData
		}
		if rva >= s.virtualAddress && rva < s.virtualAddress+size {
			return s
		}
	}
	return nil
}

func (pf *peFile) rvaToFileOffset(rva uint32) int {
	s := pf.getOwnerSection(rva)
	if s == nil {
		return -1
	}
	return int(rva - (s.virtualAddress - s.pointerToRawData))
}

func (pf *peFile) vaToRva(va uint64) uint32 {
	return uint32(va - pf.imageBase())
}

func (pf *peFile) vaToFileOffset(va uint64) int {
	return pf.rvaToFileOffset(pf.vaToRva(va))
}

func (pf *peFile) tlsCallbacks() []uint64 {
	tlsVA, tlsSz := pf.dataDirectory(imageDirectoryEntryTLS)
	if tlsVA == 0 || tlsSz == 0 {
		return nil
	}
	tlsOff := pf.rvaToFileOffset(tlsVA)
	if tlsOff < 0 {
		return nil
	}
	var cbVA uint64
	if pf.is64 {
		cbVA = pf.getU64FromFile(tlsOff + 24)
	} else {
		cbVA = uint64(pf.getU32FromFile(tlsOff + 12))
	}
	if cbVA == 0 {
		return nil
	}
	cbOff := pf.rvaToFileOffset(uint32(cbVA - pf.imageBase()))
	if cbOff < 0 {
		return nil
	}
	var out []uint64
	step := 8
	fmtSize := 8
	if !pf.is64 {
		step = 4
		fmtSize = 4
	}
	for cbOff+step <= len(pf.fileData) {
		var v uint64
		if pf.is64 {
			v = pf.getU64FromFile(cbOff)
		} else {
			v = uint64(pf.getU32FromFile(cbOff))
		}
		if v == 0 {
			break
		}
		out = append(out, v)
		cbOff += step
	}
	_ = fmtSize
	return out
}

func (pf *peFile) getU32FromFile(off int) uint32 {
	if off+4 > len(pf.fileData) {
		return 0
	}
	return binary.LittleEndian.Uint32(pf.fileData[off : off+4])
}

func (pf *peFile) getU64FromFile(off int) uint64 {
	if off+8 > len(pf.fileData) {
		return 0
	}
	return binary.LittleEndian.Uint64(pf.fileData[off : off+8])
}

func (pf *peFile) removeSection(section *peSection) {
	for i, s := range pf.sections {
		if s == section {
			pf.sections = append(pf.sections[:i], pf.sections[i+1:]...)
			break
		}
	}
	binary.LittleEndian.PutUint16(pf.fileHeaderBytes[2:4], uint16(len(pf.sections)))
}

func (pf *peFile) rebuildSections() {
	if len(pf.sections) == 0 {
		return
	}
	secAlign := pf.sectionAlignment()
	fileAlign := pf.fileAlignment()
	// 按 virtualAddress 排序
	for i := 0; i < len(pf.sections); i++ {
		for j := i + 1; j < len(pf.sections); j++ {
			if pf.sections[j].virtualAddress < pf.sections[i].virtualAddress {
				pf.sections[i], pf.sections[j] = pf.sections[j], pf.sections[i]
			}
		}
	}
	sizeOfHeaders := pf.getU32(60)
	currentVA := alignUp(sizeOfHeaders, secAlign)
	currentRaw := alignUp(sizeOfHeaders, fileAlign)
	for _, s := range pf.sections {
		if s.virtualSize != 0 {
			s.virtualSize = alignUp(s.virtualSize, secAlign)
		}
		if s.sizeOfRawData != 0 {
			s.sizeOfRawData = alignUp(s.sizeOfRawData, fileAlign)
		}
		if s.sizeOfRawData != 0 && len(s.raw) < int(s.sizeOfRawData) {
			padded := make([]byte, s.sizeOfRawData)
			copy(padded, s.raw)
			s.raw = padded
		}
	}
	last := pf.sections[len(pf.sections)-1]
	pf.setSizeOfImage(alignUp(last.virtualAddress+last.virtualSize, secAlign))
	_ = currentVA
	_ = currentRaw
}

// write 将修改后的 PE 写回磁盘。
func (pf *peFile) write(outPath string, zeroDosStub, recalcChecksum bool) error {
	pf.setChecksum(0)
	dos := make([]byte, len(pf.dosHeader))
	copy(dos, pf.dosHeader)
	stub := make([]byte, len(pf.dosStubData))
	copy(stub, pf.dosStubData)
	if zeroDosStub {
		for i := range stub {
			stub[i] = 0
		}
	}
	eLfanew := imageDosHeaderSize + len(stub)
	binary.LittleEndian.PutUint32(dos[60:64], uint32(eLfanew))
	ntSig := []byte("PE\x00\x00")
	binary.LittleEndian.PutUint16(pf.fileHeaderBytes[16:18], uint16(pf.optSize))
	binary.LittleEndian.PutUint16(pf.fileHeaderBytes[2:4], uint16(len(pf.sections)))
	headers := append(append(append([]byte{}, dos...), stub...), ntSig...)
	headers = append(headers, pf.fileHeaderBytes...)
	headers = append(headers, pf.optionalHeader...)

	secHeaders := []byte{}
	for _, s := range pf.sections {
		secHeaders = append(secHeaders, s.pack()...)
	}
	headers = append(headers, secHeaders...)

	sorted := make([]*peSection, len(pf.sections))
	copy(sorted, pf.sections)
	for i := 0; i < len(sorted); i++ {
		for j := i + 1; j < len(sorted); j++ {
			pa := sorted[i].pointerToRawData
			pb := sorted[j].pointerToRawData
			if pa == 0 {
				pa = 0xFFFFFFFF
			}
			if pb == 0 {
				pb = 0xFFFFFFFF
			}
			if pa > pb {
				sorted[i], sorted[j] = sorted[j], sorted[i]
			}
		}
	}
	if len(sorted) > 0 && sorted[0].pointerToRawData != 0 {
		firstPRD := int(sorted[0].pointerToRawData)
		if len(headers) < firstPRD {
			padding := make([]byte, firstPRD-len(headers))
			headers = append(headers, padding...)
		} else if len(headers) > firstPRD {
			fmt.Printf("[!] Header overflow: headers size %d > first PRD %d\n", len(headers), firstPRD)
		}
	}
	maxEnd := len(headers)
	for _, s := range pf.sections {
		if s.pointerToRawData != 0 && s.sizeOfRawData != 0 {
			end := int(s.pointerToRawData) + int(s.sizeOfRawData)
			if end > maxEnd {
				maxEnd = end
			}
		}
	}
	out := make([]byte, maxEnd)
	copy(out, headers)
	for _, s := range pf.sections {
		if s.pointerToRawData != 0 && s.sizeOfRawData != 0 {
			data := s.raw
			if len(data) < int(s.sizeOfRawData) {
				data = append(data, make([]byte, int(s.sizeOfRawData)-len(data))...)
			}
			copy(out[s.pointerToRawData:int(s.pointerToRawData)+int(s.sizeOfRawData)], data)
		}
	}
	if err := os.WriteFile(outPath, out, 0644); err != nil {
		return err
	}
	if recalcChecksum {
		recalcPeChecksum(outPath, eLfanew)
	}
	return nil
}

// recalcPeChecksum 使用 imagehlp!MapFileAndCheckSumA 重新计算 PE 校验和（仅 Windows）。
func recalcPeChecksum(path string, eLfanew int) {
	dll, err := windows.LoadDLL("imagehlp.dll")
	if err != nil {
		return
	}
	defer dll.Release()
	proc, err := dll.FindProc("MapFileAndCheckSumA")
	if err != nil {
		return
	}
	utf16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	var orig, newc uint32
	r, _, _ := proc.Call(
		uintptr(unsafe.Pointer(utf16)),
		uintptr(unsafe.Pointer(&orig)),
		uintptr(unsafe.Pointer(&newc)),
	)
	if r == 0 && newc != 0 {
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			return
		}
		defer f.Close()
		off := int64(eLfanew) + 4 + imageFileHeaderSize + 64
		f.Seek(off, 0)
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], newc)
		f.Write(b[:])
	}
}

// ── 轻量 x86-32 反汇编（用于 v2.0 / v2.1 的 mov 立即数扫描） ──────────────────

type movImmEntry struct {
	isMem bool
	imm   uint32
}

// decodeX86 解码一条 32 位 x86 指令，返回指令长度与（若为 mov 立即数）立即数值。
// 长度返回 0 表示无法解码，调用方应停止扫描。
func decodeX86(code []byte, off int) (int, *movImmEntry) {
	if off >= len(code) {
		return 0, nil
	}
	p := off
	operandSize := 32
	// 处理 legacy 前缀
	for p < len(code) {
		switch code[p] {
		case 0x66:
			operandSize = 16
		case 0x67, 0xF0, 0xF2, 0xF3, 0x2E, 0x36, 0x3E, 0x26, 0x64, 0x65:
		default:
			goto opcode
		}
		p++
	}
opcode:
	if p >= len(code) {
		return 0, nil
	}
	op := code[p]
	p++

	// 两字节 opcode (0F xx)
	if op == 0x0F {
		if p >= len(code) {
			return 0, nil
		}
		op2 := code[p]
		p++
		switch {
		case op2 >= 0x80 && op2 <= 0x8F: // jcc rel32（无 ModRM）
			p += 4
			return p - off, nil
		case op2 == 0x38 || op2 == 0x3A: // 三字节 opcode
			if p >= len(code) {
				return 0, nil
			}
			p++ // op3
			_, p = parseModRM(code, p)
			return p - off, nil
		case op2 == 0x05, op2 == 0x31, op2 == 0xA2, op2 == 0x77, op2 == 0x0B,
			op2 == 0x1E, op2 == 0x38, op2 == 0x3F, op2 == 0x09, op2 == 0x34, op2 == 0x35:
			return p - off, nil // 无 ModRM 的特权/杂项指令
		default:
			_, p = parseModRM(code, p)
			return p - off, nil
		}
	}

	switch {
	case op >= 0x40 && op <= 0x4F: // inc/dec reg32
		return p - off, nil
	case op >= 0x50 && op <= 0x5F: // push/pop reg32
		return p - off, nil
	case op >= 0x58 && op <= 0x5F: // pop reg32（与上面重复，安全保留）
		return p - off, nil
	case op == 0x68: // push imm32
		p += 4
		return p - off, nil
	case op == 0x6A: // push imm8
		p += 1
		return p - off, nil
	case op == 0x69: // imul r32, r/m32, imm32
		_, p = parseModRM(code, p)
		p += 4
		return p - off, nil
	case op == 0x6B: // imul r32, r/m32, imm8
		_, p = parseModRM(code, p)
		p += 1
		return p - off, nil
	case op >= 0xB0 && op <= 0xB7: // mov r8, imm8
		p += 1
		return p - off, nil
	case op >= 0xB8 && op <= 0xBF: // mov r32, imm32（或 r16）
		var imm uint32
		if operandSize == 16 {
			if p+2 > len(code) {
				return 0, nil
			}
			imm = uint32(code[p]) | uint32(code[p+1])<<8
			p += 2
		} else {
			if p+4 > len(code) {
				return 0, nil
			}
			imm = binary.LittleEndian.Uint32(code[p : p+4])
			p += 4
		}
		return p - off, &movImmEntry{isMem: false, imm: imm}
	case op == 0xC6: // mov r/m8, imm8
		_, p = parseModRM(code, p)
		p += 1
		return p - off, nil
	case op == 0xC7: // mov r/m32, imm32（或 imm16）
		isMem, np := parseModRM(code, p)
		p = np
		var imm uint32
		if p >= len(code) {
			return 0, nil
		}
		if operandSize == 16 {
			imm = uint32(code[p]) | uint32(code[p+1])<<8
			p += 2
		} else {
			if p+4 > len(code) {
				return 0, nil
			}
			imm = binary.LittleEndian.Uint32(code[p : p+4])
			p += 4
		}
		return p - off, &movImmEntry{isMem: isMem, imm: imm}
	case op >= 0x88 && op <= 0x8B: // mov r/m, r 或 r, r/m
		_, p = parseModRM(code, p)
		return p - off, nil
	case op == 0x8D: // lea r, m
		_, p = parseModRM(code, p)
		return p - off, nil
	case op == 0x8F: // pop r/m
		_, p = parseModRM(code, p)
		return p - off, nil
	case op == 0x98: // cwde
		return p - off, nil
	case op == 0x99: // cdq
		return p - off, nil
	case op == 0x90: // nop
		return p - off, nil
	case op == 0xC2: // ret imm16
		p += 2
		return p - off, nil
	case op == 0xC3, op == 0xC9: // ret / leave
		return p - off, nil
	case op == 0xE8: // call rel32
		p += 4
		return p - off, nil
	case op == 0xE9: // jmp rel32
		p += 4
		return p - off, nil
	case op == 0xEB: // jmp rel8
		p += 1
		return p - off, nil
	case op >= 0x70 && op <= 0x7F: // jcc rel8
		p += 1
		return p - off, nil
	case op >= 0xE0 && op <= 0xE2: // loop/loope/loopne rel8
		p += 1
		return p - off, nil
	case op == 0xA0, op == 0xA2: // mov al, [disp32] / mov [disp32], al
		p += 4
		return p - off, nil
	case op == 0xA1: // mov eax, [disp32]
		p += 4
		return p - off, nil
	case op == 0xA3: // mov [disp32], eax
		p += 4
		return p - off, nil
	case op == 0xF6, op == 0xF7: // 测试/算术（/0,/1 带立即数）
		_, p = parseModRM(code, p)
		if p < len(code) {
			rm := code[p-1] >> 3 & 0x07
			if rm == 0 || rm == 1 {
				if op == 0xF7 {
					p += 4
				} else {
					p += 1
				}
			}
		}
		return p - off, nil
	case op == 0xFE, op == 0xFF: // inc/dec/call/jmp/push
		_, p = parseModRM(code, p)
		return p - off, nil
	case op >= 0x00 && op <= 0x3D: // add/or/adc/sbb/and/sub/xor/cmp
		if (op&0x07) == 0x04 || (op&0x07) == 0x05 {
			// 累加器立即数形式（al/eax, imm）
			if op == 0x05 || op == 0x0D || op == 0x15 || op == 0x1D ||
				op == 0x25 || op == 0x2D || op == 0x35 || op == 0x3D {
				p += 4
			} else {
				p += 1
			}
			return p - off, nil
		}
		// 其余为 ModRM 形式
		_, p = parseModRM(code, p)
		return p - off, nil
	case op == 0x80, op == 0x81, op == 0x83: // grp1 r/m, imm
		_, p = parseModRM(code, p)
		if op == 0x81 {
			p += 4
		} else {
			p += 1
		}
		return p - off, nil
	}
	return 0, nil
}

// parseModRM 解析 ModRM（及可能的 SIB / 位移），返回是否为内存操作数与新偏移。
func parseModRM(code []byte, p int) (bool, int) {
	if p >= len(code) {
		return false, p
	}
	modrm := code[p]
	p++
	mod := modrm >> 6
	rm := modrm & 0x07
	isMem := mod != 3
	if mod == 3 {
		return isMem, p
	}
	if rm == 4 { // SIB
		if p >= len(code) {
			return isMem, p
		}
		sib := code[p]
		p++
		base := sib & 0x07
		// index := (sib >> 3) & 0x07
		if base == 5 && mod == 0 {
			p += 4 // disp32
		}
	}
	switch mod {
	case 0:
		if rm == 5 {
			p += 4 // disp32（无基址）
		}
	case 1:
		p += 1 // disp8
	case 2:
		p += 4 // disp32
	}
	return isMem, p
}

// scanMovImm 从入口代码扫描所有 mov 立即数指令，按出现顺序返回。
func scanMovImm(code []byte) []movImmEntry {
	var out []movImmEntry
	off := 0
	for len(out) < 64 && off < len(code) {
		length, entry := decodeX86(code, off)
		if length == 0 {
			break
		}
		if entry != nil {
			out = append(out, *entry)
		}
		off += length
	}
	return out
}

// ── 选项与变体接口 ──────────────────────────────────────────────────────────

type steamlessOptions struct {
	keepBindSection     bool
	zeroDosStub         bool
	dontRealignSections bool
	recalculateChecksum bool
	dumpPayload         bool
	dumpDrmp            bool
	useExperimental     bool
	stripDsstext        bool
}

type steamVariant interface {
	name() string
	detect(pe *peFile) bool
	process(pe *peFile, opts steamlessOptions, logFn func(string)) bool
}

// ── SteamStub Variant 1.0 (x86) ─────────────────────────────────────────────

type variant10x86 struct{}

func (variant10x86) name() string { return "SteamStub Variant 1.0 (x86)" }

func (variant10x86) detect(pe *peFile) bool {
	if pe.is64 {
		return false
	}
	bind := pe.getSectionByName(".bind")
	if bind == nil {
		return false
	}
	return patternFind(bind.raw, "60 81 EC 00 10 00 00 BE ?? ?? ?? ?? B9", 0) != -1
}

func (variant10x86) process(pe *peFile, opts steamlessOptions, logFn func(string)) bool {
	bind := pe.getSectionByName(".bind")
	if bind == nil {
		return false
	}
	bindBytes := bind.raw
	off := patternFind(bindBytes, "60 81 EC 00 10 00 00 BE ?? ?? ?? ?? B9", 0)
	if off < 0 {
		return false
	}
	headerVA := binary.LittleEndian.Uint32(bindBytes[off+8 : off+12])
	headerRVA := headerVA - uint32(pe.imageBase())
	headerSize := uint32(bindBytes[off+13]) * 4
	headerOffInBind := int(headerRVA - bind.virtualAddress)
	if headerOffInBind < 0 || headerOffInBind+int(headerSize) > len(bindBytes) {
		logFn("[!] V1.0: header out of range")
		return false
	}
	header := make([]byte, headerSize)
	copy(header, bindBytes[headerOffInBind:headerOffInBind+int(headerSize)])
	for x := 0; x < int(headerSize); x++ {
		header[x] ^= byte(x * x)
	}
	expected := pe.addressOfEntryPoint() + uint32(pe.imageBase())
	found := false
	for dwOff := 0; dwOff+4 <= int(headerSize) && dwOff < 32; dwOff += 4 {
		if binary.LittleEndian.Uint32(header[dwOff:dwOff+4]) == expected {
			found = true
			break
		}
	}
	if !found {
		bindFunc := binary.LittleEndian.Uint32(header[8:12])
		logFn(fmt.Sprintf("[!] V1.0: BindFunction not found (hdr[8]=0x%X, expected 0x%X)", bindFunc, expected))
		return false
	}
	oepOff := patternFind(bindBytes, "61 B8 ?? ?? ?? ?? FF E0", 0)
	if oepOff < 0 {
		logFn("[!] V1.0: OEP pattern not found")
		return false
	}
	oepVA := binary.LittleEndian.Uint32(bindBytes[oepOff+2 : oepOff+6])
	oepRVA := oepVA - uint32(pe.imageBase())
	pe.setAddressOfEntryPoint(oepRVA)
	if !opts.keepBindSection {
		pe.removeSection(bind)
	}
	if !opts.dontRealignSections {
		pe.rebuildSections()
	}
	return true
}

// ── SteamStub Variant 2.0 (x86) ─────────────────────────────────────────────

type variant20x86 struct{}

func (variant20x86) name() string { return "SteamStub Variant 2.0 (x86)" }

func (variant20x86) detect(pe *peFile) bool {
	if pe.is64 {
		return false
	}
	bind := pe.getSectionByName(".bind")
	if bind == nil {
		return false
	}
	return patternFind(bind.raw, "53 51 52 56 57 55 8B EC 81 EC 00 10 00 00 BE", 0) != -1
}

func (variant20x86) process(pe *peFile, opts steamlessOptions, logFn func(string)) bool {
	epOff := pe.rvaToFileOffset(pe.addressOfEntryPoint())
	if epOff < 4 {
		return false
	}
	sig := binary.LittleEndian.Uint32(pe.fileData[epOff-4 : epOff])
	if sig != steamStubV3_0Signature {
		logFn(fmt.Sprintf("[!] V2.0: signature 0x%X not found", steamStubV3_0Signature))
		return false
	}
	code := pe.fileData[epOff : epOff+16384]
	if len(code) < 16384 {
		code = pe.fileData[epOff:]
	}
	entries := scanMovImm(code)
	var structOffset, structSize uint32
	gotOffset := false
	for _, e := range entries {
		if e.isMem {
			continue
		}
		if !gotOffset {
			structOffset = e.imm - uint32(pe.imageBase())
			gotOffset = true
		} else {
			structSize = e.imm * 4
			break
		}
	}
	if !gotOffset || structSize == 0 {
		logFn("[!] V2.0: could not locate header offset/size")
		return false
	}
	headerFileOff := pe.rvaToFileOffset(structOffset)
	if headerFileOff < 0 {
		return false
	}
	header := make([]byte, structSize)
	copy(header, pe.fileData[headerFileOff:headerFileOff+int(structSize)])
	steamXor(header, len(header), 1)
	if len(header) != 856 && len(header) != 884 && len(header) != 952 {
		logFn(fmt.Sprintf("[!] V2.0: unexpected header size %d", len(header)))
	}
	var oep, codeVA, codeSize, codeXor uint32
	flags := binary.LittleEndian.Uint32(header[0:4])
	switch len(header) {
	case 856:
		oep = binary.LittleEndian.Uint32(header[20:24])
		codeVA = binary.LittleEndian.Uint32(header[36:40])
		codeSize = binary.LittleEndian.Uint32(header[40:44])
		codeXor = binary.LittleEndian.Uint32(header[44:48])
	case 884:
		oep = binary.LittleEndian.Uint32(header[20:24])
		codeVA = binary.LittleEndian.Uint32(header[40:44])
		codeSize = binary.LittleEndian.Uint32(header[44:48])
		codeXor = binary.LittleEndian.Uint32(header[48:52])
	default:
		oep = binary.LittleEndian.Uint32(header[20:24])
		codeVA = binary.LittleEndian.Uint32(header[48:52])
		codeSize = binary.LittleEndian.Uint32(header[52:56])
		codeXor = binary.LittleEndian.Uint32(header[56:60])
	}
	oepRVA := oep - uint32(pe.imageBase())
	if flags&stubFlagNoEncryption != 0 {
		codeFileOff := pe.rvaToFileOffset(codeVA)
		if codeFileOff >= 0 && codeSize > 0 {
			buf := make([]byte, codeSize)
			copy(buf, pe.fileData[codeFileOff:codeFileOff+int(codeSize)])
			steamXor(buf, len(buf), codeXor)
			owner := pe.getOwnerSection(codeVA)
			if owner != nil {
				rel := codeVA - owner.virtualAddress
				copy(owner.raw[rel:rel+codeSize], buf)
			}
		}
	}
	pe.setAddressOfEntryPoint(oepRVA)
	bind := pe.getSectionByName(".bind")
	if bind != nil && !opts.keepBindSection {
		pe.removeSection(bind)
	}
	if !opts.dontRealignSections {
		pe.rebuildSections()
	}
	return true
}

// ── SteamStub Variant 2.1 (x86) ─────────────────────────────────────────────

type variant21x86 struct{}

func (variant21x86) name() string { return "SteamStub Variant 2.1 (x86)" }

func (variant21x86) detect(pe *peFile) bool {
	if pe.is64 {
		return false
	}
	bind := pe.getSectionByName(".bind")
	if bind == nil {
		return false
	}
	return patternFind(bind.raw, "53 51 52 56 57 55 8B EC 81 EC 00 10 00 00 C7", 0) != -1
}

func (variant21x86) process(pe *peFile, opts steamlessOptions, logFn func(string)) bool {
	epOff := pe.rvaToFileOffset(pe.addressOfEntryPoint())
	if epOff < 4 {
		return false
	}
	sig := binary.LittleEndian.Uint32(pe.fileData[epOff-4 : epOff])
	if sig != steamStubV3_0Signature {
		logFn(fmt.Sprintf("[!] V2.1: signature 0x%X not found", steamStubV3_0Signature))
		return false
	}
	code := pe.fileData[epOff : epOff+4096]
	if len(code) < 4096 {
		code = pe.fileData[epOff:]
	}
	var structOffset, structSize, structXorKey uint32
	for _, e := range scanMovImm(code) {
		if structOffset != 0 && structSize != 0 && structXorKey != 0 {
			break
		}
		if e.isMem {
			if structOffset == 0 {
				structOffset = e.imm - uint32(pe.imageBase())
			} else {
				structXorKey = e.imm
			}
		} else {
			structSize = e.imm * 4
		}
	}
	if structOffset == 0 {
		logFn("[!] V2.1: could not locate structure info")
		return false
	}
	headerFileOff := pe.rvaToFileOffset(structOffset)
	if headerFileOff < 0 {
		return false
	}
	header := make([]byte, structSize)
	copy(header, pe.fileData[headerFileOff:headerFileOff+int(structSize)])
	xorKey := steamXor(header, len(header), structXorKey)
	isD0 := structSize/4 == 208
	var offPayloadVA, offPayloadSize, offDrmpVA, offDrmpSize, offXteaKeys uint32
	if isD0 {
		offPayloadVA, offPayloadSize, offDrmpVA, offDrmpSize, offXteaKeys = 32, 36, 56, 60, 64
	} else {
		offPayloadVA, offPayloadSize, offDrmpVA, offDrmpSize, offXteaKeys = 36, 40, 60, 64, 68
	}
	payloadVA := binary.LittleEndian.Uint32(header[offPayloadVA : offPayloadVA+4])
	payloadSize := binary.LittleEndian.Uint32(header[offPayloadSize : offPayloadSize+4])
	drmpVAOff := binary.LittleEndian.Uint32(header[offDrmpVA : offDrmpVA+4])
	drmpSizeOff := binary.LittleEndian.Uint32(header[offDrmpSize : offDrmpSize+4])
	xteaKeysOff := binary.LittleEndian.Uint32(header[offXteaKeys : offXteaKeys+4])
	payloadAddr := pe.rvaToFileOffset(payloadVA - uint32(pe.imageBase()))
	if payloadAddr < 0 {
		logFn("[!] V2.1: payload VA not resolvable")
		return false
	}
	payload := make([]byte, payloadSize)
	copy(payload, pe.fileData[payloadAddr:payloadAddr+int(payloadSize)])
	xorKey = steamXor(payload, len(payload), xorKey)
	if opts.dumpPayload {
		os.WriteFile(pe.path+".payload", payload, 0644)
	}
	drmpVA := binary.LittleEndian.Uint32(payload[drmpVAOff : drmpVAOff+4])
	drmpSize := binary.LittleEndian.Uint32(payload[drmpSizeOff : drmpSizeOff+4])
	drmpAddr := pe.rvaToFileOffset(drmpVA - uint32(pe.imageBase()))
	drmp := make([]byte, drmpSize)
	copy(drmp, pe.fileData[drmpAddr:drmpAddr+int(drmpSize)])
	var xteaKeys []uint32
	pp := int(xteaKeysOff)
	for pp+4 <= len(payload) {
		xteaKeys = append(xteaKeys, binary.LittleEndian.Uint32(payload[pp:pp+4]))
		pp += 4
	}
	xteaDecryptPass1(drmp, len(drmp), xteaKeys)
	if opts.dumpDrmp {
		os.WriteFile(pe.path+".SteamDRMP.dll", drmp, 0644)
	}
	drmpBlock := patternFind(drmp, "8B ?? ?? ?? ?? ?? 89 ?? ?? ?? ?? ?? 8B ?? ?? ?? ?? ?? 89 ?? ?? ?? ?? ?? 8B ?? ?? ?? ?? ?? 89 ?? ?? ?? ?? ?? 8B ?? ?? ?? ?? ?? 89 ?? ?? ?? ?? ?? 8D ?? ?? ?? ?? ?? 05", 0)
	useFallback := false
	if drmpBlock == -1 {
		drmpBlock = patternFind(drmp, "8B ?? ?? ?? ?? ?? 89 ?? ?? ?? ?? ?? 8B ?? ?? ?? ?? ?? 89 ?? ?? ?? ?? ?? 8B ?? ?? ?? ?? ?? 89 ?? ?? ?? ?? ?? 8B ?? ?? ?? ?? ?? 89 ?? ?? ?? ?? ?? 8B", 0)
		if drmpBlock == -1 {
			drmpBlock = patternFind(drmp, "8B ?? ?? ?? ?? ?? 89 ?? ?? ?? ?? ?? 8B ?? ?? ?? ?? ?? A3 ?? ?? ?? ?? 8B ?? ?? ?? ?? ?? A3 ?? ?? ?? ?? 8B ?? ?? ?? ?? ?? A3 ?? ?? ?? ?? 8B", 0)
			if drmpBlock == -1 {
				logFn("[!] V2.1: could not find SteamDRMP offsets block")
				return false
			}
			useFallback = true
		}
	}
	block := drmp[drmpBlock : drmpBlock+1024]
	var positions []int
	if useFallback {
		positions = []int{2, 14, 25, 36, 47, 61, 72}
	} else {
		positions = []int{2, 14, 26, 38, 50, 62, 67}
	}
	offs := make([]int, 0, 8)
	for i := 0; i < 7; i++ {
		offs = append(offs, int(int32(binary.LittleEndian.Uint32(block[positions[i]:positions[i]+4]))))
	}
	aesIVOff := offs[6]
	offs = append(offs, aesIVOff+16)
	flags := binary.LittleEndian.Uint32(payload[offs[0] : offs[0]+4])
	codeVARaw := binary.LittleEndian.Uint32(payload[offs[3] : offs[3]+4])
	codeSection := pe.getOwnerSection(codeVARaw - uint32(pe.imageBase()))
	oepVA := binary.LittleEndian.Uint32(payload[offs[2] : offs[2]+4])
	if flags&stubFlagNoEncryption == 0 && codeSection != nil {
		aesKey := payload[offs[5] : offs[5]+32]
		aesIV := payload[offs[6] : offs[6]+16]
		stolen := payload[offs[7] : offs[7]+16]
		encryptedSize := binary.LittleEndian.Uint32(payload[offs[4] : offs[4]+4])
		codeFileOff := pe.rvaToFileOffset(codeSection.virtualAddress)
		cipherData := pe.fileData[codeFileOff : codeFileOff+int(encryptedSize)]
		combined := append(append([]byte{}, stolen...), cipherData...)
		combinedTrim := combined[:len(combined)/16*16]
		aes := &aesHelper{key: aesKey, iv: aesIV}
		aes.rebuildIV()
		dec := aes.decrypt(combinedTrim)
		rel := uint32(0)
		copy(codeSection.raw[rel:rel+uint32(len(dec))], dec)
	}
	pe.setAddressOfEntryPoint(oepVA - uint32(pe.imageBase()))
	bind := pe.getSectionByName(".bind")
	if bind != nil && !opts.keepBindSection {
		pe.removeSection(bind)
	}
	if !opts.dontRealignSections {
		pe.rebuildSections()
	}
	return true
}

// ── DSS Protector ───────────────────────────────────────────────────────────

type dssInfo struct {
	dosKey   uint32
	xorConst uint32
	headerVA uint64
	dsstext  *peSection
	bind     *peSection
}

func detectDSS(pe *peFile) *dssInfo {
	if pe.is64 {
		return nil
	}
	if pe.getSectionByName(".dsstext") == nil {
		return nil
	}
	dosKey := binary.LittleEndian.Uint32(pe.fileData[36:40])
	if dosKey == 0 {
		return nil
	}
	epRVA := pe.addressOfEntryPoint()
	epSec := pe.getOwnerSection(epRVA)
	if epSec == nil || epSec.name != ".dsstext" {
		return nil
	}
	epOff := pe.rvaToFileOffset(epRVA)
	if epOff < 0 {
		return nil
	}
	scanLen := 1024
	if epOff+scanLen > len(pe.fileData) {
		scanLen = len(pe.fileData) - epOff
	}
	scan := pe.fileData[epOff : epOff+scanLen]
	match := patternFind(scan, "8B 40 24 35 ?? ?? ?? ?? 03 45 ?? 89 45", 0)
	var xorConst uint32
	var headerVA uint64
	if match != -1 {
		xorConst = binary.LittleEndian.Uint32(scan[match+4 : match+8])
		headerVA = pe.imageBase() + uint64((xorConst^dosKey)&0xFFFFFFFF)
	}
	return &dssInfo{
		dosKey:   dosKey,
		xorConst: xorConst,
		headerVA: headerVA,
		dsstext:  pe.getSectionByName(".dsstext"),
		bind:     pe.getSectionByName(".bind"),
	}
}

func reportDSS(pe *peFile, info *dssInfo, logFn func(string)) {
	logFn("[!] DSS Protector (outer wrapper) detected")
	if info.dsstext != nil {
		logFn(fmt.Sprintf("    .dsstext   VA=0x%X size=0x%X", info.dsstext.virtualAddress, info.dsstext.sizeOfRawData))
	}
	if info.bind != nil {
		logFn(fmt.Sprintf("    .bind      VA=0x%X size=0x%X (zlib-packed on disk - SteamStub only visible post-DSS)", info.bind.virtualAddress, info.bind.sizeOfRawData))
	}
	logFn(fmt.Sprintf("    DOS[0x24]  = 0x%08X  (DSS XOR key)", info.dosKey))
	if info.xorConst != 0 {
		logFn(fmt.Sprintf("    EP XOR const = 0x%08X", info.xorConst))
		logFn(fmt.Sprintf("    Runtime header VA = 0x%X (populated at runtime, zero on disk)", info.headerVA))
	} else {
		logFn("[!] EP XOR constant pattern not found - newer DSS revision?")
	}
	logFn("    DSS does not encrypt .bind/.text (only reroutes the PE entry point);")
	logFn("    static unwrap strips .dsstext and restores the SteamStub EP.")
}

func tryUnwrapDSS(pe *peFile, info *dssInfo, opts steamlessOptions, logFn func(string)) bool {
	bind := info.bind
	if bind == nil {
		logFn("[DSS] no .bind section - cannot locate SteamStub EP")
		return false
	}
	bindBytes := bind.raw
	var pat string
	if pe.is64 {
		pat = "E8 00 00 00 00 50 53 51 52 56 57 55 41 50"
	} else {
		pat = "E8 00 00 00 00 50 53 51 52 56 57 55 8B 44 24 1C 2D 05 00 00 00 8B CC 83 E4 F0 51 51 51 50"
	}
	stubOff := patternFind(bindBytes, pat)
	if stubOff < 0 {
		logFn("[DSS] SteamStub v3 bind-stub pattern not found in .bind - can't determine original EP")
		return false
	}
	steamstubEPRVA := bind.virtualAddress + uint32(stubOff)
	logFn(fmt.Sprintf("[DSS] SteamStub EP located at RVA 0x%X (bind offset 0x%X)", steamstubEPRVA, stubOff))
	var patterns []struct {
		pat    string
		immOff int
	}
	if pe.is64 {
		patterns = []struct {
			pat    string
			immOff int
		}{
			{"48 8D 91 ?? ?? ?? ?? 48", 3},
			{"48 8D 91 ?? ?? ?? ?? 41", 3},
			{"48 C7 84 24 ?? ?? ?? ?? ?? ?? ?? ?? 48", 8},
		}
	} else {
		patterns = []struct {
			pat    string
			immOff int
		}{
			{"55 8B EC 81 EC ?? ?? ?? ?? 53 ?? ?? ?? ?? ?? 68", 16},
			{"55 8B EC 81 EC ?? ?? ?? ?? 53 ?? ?? ?? ?? ?? 8D 83", 22},
			{"55 8B EC 81 EC ?? ?? ?? ?? 56 ?? ?? ?? ?? ?? ?? ?? ?? ?? ?? 8D", 16},
		}
	}
	hs := uint32(0)
	for _, pp := range patterns {
		o := patternFind(bindBytes, pp.pat)
		if o >= 0 {
			hs = uint32(int32(binary.LittleEndian.Uint32(bindBytes[o+pp.immOff : o+pp.immOff+4])))
			if hs != 0 {
				break
			}
		}
	}
	if hs != 0 {
		hdrOff := stubOff - int(hs)
		if hdrOff >= 0 && hdrOff+int(hs) <= len(bindBytes) {
			raw := make([]byte, hs)
			copy(raw, bindBytes[hdrOff:hdrOff+int(hs)])
			steamXor(raw, len(raw), 0)
			sig := binary.LittleEndian.Uint32(raw[4:8])
			var ib uint64
			var oep uint32
			if !pe.is64 {
				ib = binary.LittleEndian.Uint64(raw[8:16])
				oep = binary.LittleEndian.Uint32(raw[28:32])
			} else {
				ib = pe.imageBase()
				oep = 0
			}
			if sig == steamStubV3_0Signature {
				logFn(fmt.Sprintf("[DSS] Sanity-check: header @ bind+0x%X size=0x%X decodes cleanly (Sig=OK, ImageBase=0x%X, OEP=0x%X)", hdrOff, hs, ib, oep))
			} else {
				logFn(fmt.Sprintf("[DSS] Warning: header decode at bind+0x%X failed (sig=0x%08X) - will try anyway", hdrOff, sig))
			}
		}
	}
	logFn(fmt.Sprintf("[DSS] Rewriting AddressOfEntryPoint: 0x%X -> 0x%X", pe.addressOfEntryPoint(), steamstubEPRVA))
	pe.setAddressOfEntryPoint(steamstubEPRVA)
	rebuiltImport := rebuildImportDirectory(pe)
	dsstext := info.dsstext
	if dsstext != nil {
		strip := opts.stripDsstext || rebuiltImport
		if strip {
			logFn(fmt.Sprintf("[DSS] Removing .dsstext (RVA 0x%X size 0x%X)", dsstext.virtualAddress, dsstext.sizeOfRawData))
			pe.removeSection(dsstext)
		} else {
			logFn("[DSS] Retaining .dsstext (import machinery lives there). Use --strip-dsstext at your own risk.")
		}
	}
	return true
}

func rebuildImportDirectory(pe *peFile) bool {
	rdata := pe.getSectionByName(".rdata")
	if rdata == nil {
		logFnSafe("[DSS] no .rdata - cannot rebuild import table")
		return false
	}
	iatVA, iatSize := pe.dataDirectory(12)
	if iatVA == 0 || iatSize == 0 {
		logFnSafe("[DSS] no IAT data directory - cannot rebuild import table")
		return false
	}
	iatLo, iatHi := iatVA, iatVA+iatSize
	readRdata := func(rva uint32, n int) []byte {
		off := int(rva - rdata.virtualAddress)
		if off < 0 || off+n > len(rdata.raw) {
			return nil
		}
		return rdata.raw[off : off+n]
	}
	readCstr := func(rva uint32, maxlen int) string {
		b := readRdata(rva, maxlen)
		if b == nil {
			return ""
		}
		nul := bytes.IndexByte(b, 0)
		if nul < 0 {
			return ""
		}
		return string(b[:nul])
	}
	rd := rdata.raw
	rdBase := rdata.virtualAddress
	const descSize = 20
	best := struct {
		count int
		rva   uint32
		names []string
	}{}
	for off := 0; off+descSize <= len(rd); off += 4 {
		var names []string
		p := off
		ok := true
		for p+descSize <= len(rd) {
			oft, tds, fc, nm, ft := binary.LittleEndian.Uint32(rd[p:p+4]),
				binary.LittleEndian.Uint32(rd[p+4:p+8]),
				binary.LittleEndian.Uint32(rd[p+8:p+12]),
				binary.LittleEndian.Uint32(rd[p+12:p+16]),
				binary.LittleEndian.Uint32(rd[p+16:p+20])
			if oft == 0 && tds == 0 && fc == 0 && nm == 0 && ft == 0 {
				break
			}
			if tds != 0 || fc != 0 {
				ok = false
				break
			}
			if !(iatLo <= ft && ft < iatHi) {
				ok = false
				break
			}
			if !(rdBase <= nm && nm < rdBase+uint32(len(rd))) {
				ok = false
				break
			}
			name := readCstr(nm, 64)
			if name == "" || !strings.HasSuffix(strings.ToLower(name), ".dll") {
				ok = false
				break
			}
			if oft != 0 && !(rdBase <= oft && oft < rdBase+uint32(len(rd))) {
				ok = false
				break
			}
			names = append(names, name)
			p += descSize
		}
		if ok && len(names) >= 3 && len(names) > best.count {
			best = struct {
				count int
				rva   uint32
				names []string
			}{len(names), rdBase + uint32(off), names}
		}
	}
	if best.count < 3 {
		logFnSafe("[DSS] Could not locate original IMPORT descriptor table in .rdata; leaving IMPORT directory pointed at .dsstext")
		return false
	}
	impSize := uint32((best.count + 1) * descSize)
	logFnSafe(fmt.Sprintf("[DSS] Rebuilt IMPORT directory: %d descriptors at RVA 0x%X size 0x%X  (%s)", best.count, best.rva, impSize, strings.Join(best.names, ", ")))
	pe.setDataDirectory(1, best.rva, impSize)
	return true
}

// ── SteamStub Variant 3.0 / 3.1 (x86 + x64) ─────────────────────────────────

const (
	v3BindPatternX86 = "E8 00 00 00 00 50 53 51 52 56 57 55 8B 44 24 1C 2D 05 00 00 00 8B CC 83 E4 F0 51 51 51 50"
	v3BindPatternX64 = "E8 00 00 00 00 50 53 51 52 56 57 55 41 50"
)

var (
	v3HeaderSizePatternsX86 = []struct {
		pat    string
		immOff int
	}{
		{"55 8B EC 81 EC ?? ?? ?? ?? 53 ?? ?? ?? ?? ?? 68", 16},
		{"55 8B EC 81 EC ?? ?? ?? ?? 53 ?? ?? ?? ?? ?? 8D 83", 22},
		{"55 8B EC 81 EC ?? ?? ?? ?? 56 ?? ?? ?? ?? ?? ?? ?? ?? ?? ?? 8D", 16},
	}
	v3HeaderSizePatternsX64 = []struct {
		pat    string
		immOff int
	}{
		{"48 8D 91 ?? ?? ?? ?? 48", 3},
		{"48 8D 91 ?? ?? ?? ?? 41", 3},
		{"48 C7 84 24 ?? ?? ?? ?? ?? ?? ?? ?? 48", 8},
	}
)

func detectV3HeaderSize(bindBytes []byte, patterns []struct {
	pat    string
	immOff int
}) uint32 {
	for _, pp := range patterns {
		off := patternFind(bindBytes, pp.pat)
		if off >= 0 {
			v := int32(binary.LittleEndian.Uint32(bindBytes[off+pp.immOff : off+pp.immOff+4]))
			if v < 0 {
				v = -v
			}
			return uint32(v)
		}
	}
	return 0
}

type variant30x86 struct{}

func (variant30x86) name() string { return "SteamStub Variant 3.0 (x86)" }

func (variant30x86) detect(pe *peFile) bool {
	if pe.is64 {
		return false
	}
	bind := pe.getSectionByName(".bind")
	if bind == nil {
		return false
	}
	if patternFind(bind.raw, v3BindPatternX86) == -1 {
		return false
	}
	hs := detectV3HeaderSize(bind.raw, v3HeaderSizePatternsX86)
	return hs == 176 || hs == 208
}

func (variant30x86) process(pe *peFile, opts steamlessOptions, logFn func(string)) bool {
	return processV3(pe, opts, logFn, steamStubV3_0Signature, []uint32{176, 208}, false, false)
}

type variant30x64 struct{}

func (variant30x64) name() string { return "SteamStub Variant 3.0 (x64)" }

func (variant30x64) detect(pe *peFile) bool {
	if !pe.is64 {
		return false
	}
	bind := pe.getSectionByName(".bind")
	if bind == nil {
		return false
	}
	if patternFind(bind.raw, v3BindPatternX64) == -1 {
		return false
	}
	hs := detectV3HeaderSize(bind.raw, v3HeaderSizePatternsX64)
	return hs == 176 || hs == 208
}

func (variant30x64) process(pe *peFile, opts steamlessOptions, logFn func(string)) bool {
	return processV3(pe, opts, logFn, steamStubV3_0Signature, []uint32{176, 208}, true, false)
}

type variant31x86 struct{}

func (variant31x86) name() string { return "SteamStub Variant 3.1 (x86)" }

func (variant31x86) detect(pe *peFile) bool {
	if pe.is64 {
		return false
	}
	bind := pe.getSectionByName(".bind")
	if bind == nil {
		return false
	}
	if patternFind(bind.raw, v3BindPatternX86) == -1 {
		return false
	}
	hs := detectV3HeaderSize(bind.raw, v3HeaderSizePatternsX86)
	return hs == 240
}

func (variant31x86) process(pe *peFile, opts steamlessOptions, logFn func(string)) bool {
	return processV3(pe, opts, logFn, steamStubV3_1Signature, []uint32{240}, false, true)
}

type variant31x64 struct{}

func (variant31x64) name() string { return "SteamStub Variant 3.1 (x64)" }

func (variant31x64) detect(pe *peFile) bool {
	if !pe.is64 {
		return false
	}
	bind := pe.getSectionByName(".bind")
	if bind == nil {
		return false
	}
	if patternFind(bind.raw, v3BindPatternX64) == -1 {
		return false
	}
	hs := detectV3HeaderSize(bind.raw, v3HeaderSizePatternsX64)
	return hs == 240
}

func (variant31x64) process(pe *peFile, opts steamlessOptions, logFn func(string)) bool {
	return processV3(pe, opts, logFn, steamStubV3_1Signature, []uint32{240}, true, true)
}

// parseV3Header 解析 SteamStub v3 头部。is64 决定地址字段宽度，v31 决定
// AddressOfEntryPoint / OriginalEntryPoint 是 4 字节 (v3.0) 还是 8 字节 (v3.1)。
func parseV3Header(header []byte, is64, v31 bool) map[string]uint64 {
	hdr := map[string]uint64{}
	off := 0
	rd := func(n int) uint64 {
		var v uint64
		if off+n <= len(header) {
			if n == 8 {
				v = binary.LittleEndian.Uint64(header[off : off+8])
			} else {
				v = uint64(binary.LittleEndian.Uint32(header[off : off+4]))
			}
		}
		off += n
		return v
	}
	hdr["XorKey"] = rd(4)
	hdr["Signature"] = rd(4)
	hdr["ImageBase"] = rd(8)
	hdr["AddressOfEntryPoint"] = rd(8)
	if !v31 {
		// 回退到 4 字节（v3.0 布局）：上面多读了 4 字节，修正偏移
		off -= 4
		hdr["AddressOfEntryPoint"] = hdr["AddressOfEntryPoint"] & 0xFFFFFFFF
	}
	hdr["BindSectionOffset"] = rd(4)
	hdr["Unknown0000"] = rd(4)
	hdr["OriginalEntryPoint"] = rd(8)
	if !v31 {
		off -= 4
		hdr["OriginalEntryPoint"] = hdr["OriginalEntryPoint"] & 0xFFFFFFFF
	}
	hdr["Unknown0001"] = rd(4)
	hdr["PayloadSize"] = rd(4)
	hdr["DRMPDllOffset"] = rd(4)
	hdr["DRMPDllSize"] = rd(4)
	hdr["SteamAppId"] = rd(4)
	hdr["Flags"] = rd(4)
	hdr["BindSectionVirtualSize"] = rd(4)
	hdr["Unknown0002"] = rd(4)
	if is64 {
		hdr["CodeSectionVirtualAddress"] = rd(8)
		hdr["CodeSectionRawSize"] = rd(8)
	} else {
		hdr["CodeSectionVirtualAddress"] = rd(4)
		hdr["CodeSectionRawSize"] = rd(4)
	}
	// 跳过 AES_Key(32)+AES_IV(16)+Stolen(16) 以便后续精确提取
	off += 32 + 16 + 16
	return hdr
}

// processV3 是 SteamStub v3.0 / v3.1（x86 / x64）的统一处理流程。
func processV3(pe *peFile, opts steamlessOptions, logFn func(string), signature uint32, headerSizes []uint32, is64, v31 bool) bool {
	bind := pe.getSectionByName(".bind")
	if bind == nil {
		return false
	}
	bindBytes := bind.raw
	var headerSize uint32
	if len(headerSizes) == 1 && headerSizes[0] == 240 {
		headerSize = 240
	} else {
		hs := detectV3HeaderSize(bindBytes, v3HeaderSizePatternsFor(is64))
		headerSize = hs
		if headerSize != 176 && headerSize != 208 && headerSize != 240 {
			headerSize = 176
			if is64 {
				headerSize = 208
			}
		}
	}
	epOff := pe.rvaToFileOffset(pe.addressOfEntryPoint())
	if epOff < 0 {
		return false
	}
	headerFileOff := epOff - int(headerSize)
	if headerFileOff < 0 {
		return false
	}
	header := make([]byte, headerSize)
	copy(header, pe.fileData[headerFileOff:headerFileOff+int(headerSize)])
	xorKey := steamXor(header, len(header), 0)
	hdr := parseV3Header(header, is64, v31)
	if uint32(hdr["Signature"]) != signature {
		logFn(fmt.Sprintf("[!] %s: bad signature 0x%X", variantNameFor(signature, is64), hdr["Signature"]))
		return false
	}
	payloadSize := (uint32(hdr["PayloadSize"]) + 15) & 0xFFFFFFF0
	payloadRVA := pe.addressOfEntryPoint() - uint32(hdr["BindSectionOffset"])
	payloadOff := pe.rvaToFileOffset(payloadRVA)
	if payloadOff < 0 {
		payloadOff = headerFileOff + int(headerSize)
	}
	payload := make([]byte, payloadSize)
	copy(payload, pe.fileData[payloadOff:payloadOff+int(payloadSize)])
	if len(payload) > 0 {
		steamXor(payload, len(payload), xorKey)
		if opts.dumpPayload {
			os.WriteFile(pe.path+".payload", payload, 0644)
		}
		drmp := make([]byte, hdr["DRMPDllSize"])
		copy(drmp, payload[hdr["DRMPDllOffset"]:hdr["DRMPDllOffset"]+hdr["DRMPDllSize"]])
		xteaDecryptPass1(drmp, len(drmp), extractXteaKeys(header, is64, v31))
		if opts.dumpDrmp {
			os.WriteFile(pe.path+".SteamDRMP.dll", drmp, 0644)
		}
	}
	if uint32(hdr["Flags"])&stubFlagNoEncryption == 0 && hdr["CodeSectionRawSize"] != 0 {
		codeVA := uint32(hdr["CodeSectionVirtualAddress"])
		codeRaw := uint32(hdr["CodeSectionRawSize"])
		codeFileOff := pe.rvaToFileOffset(codeVA)
		if codeFileOff >= 0 {
			aesKey, aesIV, stolen := extractAesParts(header, is64, v31)
			cipherData := pe.fileData[codeFileOff : codeFileOff+int(codeRaw)]
			combined := append(append([]byte{}, stolen...), cipherData...)
			combinedTrim := combined[:len(combined)/16*16]
			aes := &aesHelper{key: aesKey, iv: aesIV}
			aes.rebuildIV()
			dec := aes.decrypt(combinedTrim)
			owner := pe.getOwnerSection(codeVA)
			if owner != nil {
				rel := codeVA - owner.virtualAddress
				copy(owner.raw[rel:rel+uint32(len(dec))], dec)
			}
		}
	}
	pe.setAddressOfEntryPoint(uint32(hdr["OriginalEntryPoint"]))
	if bind != nil && !opts.keepBindSection {
		pe.removeSection(bind)
	}
	if !opts.dontRealignSections {
		pe.rebuildSections()
	}
	return true
}

func v3HeaderSizePatternsFor(is64 bool) []struct {
	pat    string
	immOff int
} {
	if is64 {
		return v3HeaderSizePatternsX64
	}
	return v3HeaderSizePatternsX86
}

func variantNameFor(signature uint32, is64 bool) string {
	base := "SteamStub Variant 3.0"
	if signature == steamStubV3_1Signature {
		base = "SteamStub Variant 3.1"
	}
	if is64 {
		return base + " (x64)"
	}
	return base + " (x86)"
}

func extractXteaKeys(header []byte, is64, v31 bool) []uint32 {
	// XTEA 密钥位于 AES_Key(32)+AES_IV(16)+Stolen(16) 之后。
	off := aesPartsOffset(is64, v31) + 32 + 16 + 16
	keys := make([]uint32, 0, 4)
	for i := 0; i < 4; i++ {
		if off+4 > len(header) {
			break
		}
		keys = append(keys, binary.LittleEndian.Uint32(header[off:off+4]))
		off += 4
	}
	return keys
}

// aesPartsOffset 返回 AES_Key 字段在 v3 头部中的起始偏移。
// v3.0：AEP/OEP 为 4 字节；v3.1：AEP/OEP 为 8 字节。
func aesPartsOffset(is64, v31 bool) int {
	// XorKey(4)+Signature(4)+ImageBase(8)
	off := 4 + 4 + 8
	// AddressOfEntryPoint
	if v31 {
		off += 8
	} else {
		off += 4
	}
	// BindSectionOffset(4)+Unknown0000(4)
	off += 4 + 4
	// OriginalEntryPoint
	if v31 {
		off += 8
	} else {
		off += 4
	}
	// Unknown0001(4)+PayloadSize(4)+DRMPDllOffset(4)+DRMPDllSize(4)
	// +SteamAppId(4)+Flags(4)+BindSectionVirtualSize(4)+Unknown0002(4)
	off += 4 * 8
	// CodeSectionVirtualAddress + CodeSectionRawSize
	if is64 {
		off += 8 + 8
	} else {
		off += 4 + 4
	}
	return off
}

func extractAesParts(header []byte, is64, v31 bool) (key, iv, stolen []byte) {
	off := aesPartsOffset(is64, v31)
	key = make([]byte, 32)
	iv = make([]byte, 16)
	stolen = make([]byte, 16)
	if off+32+16+16 <= len(header) {
		copy(key, header[off:off+32])
		copy(iv, header[off+32:off+48])
		copy(stolen, header[off+48:off+64])
	}
	return
}

// ── 顶层脱壳流程 ────────────────────────────────────────────────────────────

var steamlessVariants = []steamVariant{
	variant10x86{},
	variant20x86{},
	variant21x86{},
	variant31x64{},
	variant31x86{},
	variant30x64{},
	variant30x86{},
}

// steamlessUnpack 执行完整的脱壳流程，返回使用的变体名与输出路径。
func steamlessUnpack(path, out string, opts steamlessOptions, logFn func(string)) (string, string, error) {
	pe, err := newPEFile(path)
	if err != nil {
		return "", "", err
	}
	dssInfo := detectDSS(pe)
	dssPresent := dssInfo != nil
	if dssPresent {
		reportDSS(pe, dssInfo, logFn)
		if !tryUnwrapDSS(pe, dssInfo, opts, logFn) {
			return "", "", fmt.Errorf("无法继续：DSS 剥离前 SteamStub 层不可访问")
		}
	}
	attempted := map[string]bool{}
	for _, variant := range steamlessVariants {
		if !variant.detect(pe) {
			continue
		}
		cls := variant.name()
		if attempted[cls] {
			continue
		}
		attempted[cls] = true
		logFn(fmt.Sprintf("[+] Trying %s...", cls))
		peTry, e := newPEFile(path)
		if e != nil {
			continue
		}
		if dssPresent {
			di := detectDSS(peTry)
			if di == nil || !tryUnwrapDSS(peTry, di, opts, logFn) {
				logFn(fmt.Sprintf("[!] DSS unwrap failed on reparse - skipping %s", cls))
				continue
			}
		}
		if variant.process(peTry, opts, logFn) {
			if err := peTry.write(out, opts.zeroDosStub, opts.recalculateChecksum); err != nil {
				return "", "", fmt.Errorf("写入输出文件失败: %v", err)
			}
			logFn(fmt.Sprintf("[+] Unpacked with %s -> %s", cls, out))
			return cls, out, nil
		}
	}
	return "", "", fmt.Errorf("未匹配到任何变体，或所有变体均失败")
}

// ── 对外暴露的 App 方法 ─────────────────────────────────────────────────────

// SteamlessRequest 是前端发起脱壳请求的入参。
type SteamlessRequest struct {
	FilePath       string `json:"file_path"`
	OutputPath     string `json:"output_path"` // 空字符串表示原地脱壳
	KeepBind       bool   `json:"keep_bind"`
	ZeroDosStub    bool   `json:"zero_dos_stub"`
	NoRealign      bool   `json:"no_realign"`
	RecalcChecksum bool   `json:"recalc_checksum"`
	DumpPayload    bool   `json:"dump_payload"`
	DumpDrmp       bool   `json:"dump_drmp"`
	Experimental   bool   `json:"experimental"`
	StripDsstext   bool   `json:"strip_dsstext"`
}

// SteamlessResult 是脱壳 / 免 Steam 启动的结果。
type SteamlessResult struct {
	Success    bool   `json:"success"`
	Variant    string `json:"variant"`
	Message    string `json:"message"`
	OutputPath string `json:"output_path"`
}

// SteamlessUnpack 对指定 exe 执行 SteamStub 脱壳，返回可免 Steam 启动的文件。
func (a *App) SteamlessUnpack(req SteamlessRequest) SteamlessResult {
	if req.FilePath == "" {
		return SteamlessResult{Success: false, Message: "未选择文件"}
	}
	inPlace := req.OutputPath == ""
	out := req.OutputPath
	if inPlace {
		out = req.FilePath
	} else {
		ext := filepath.Ext(req.FilePath)
		base := strings.TrimSuffix(req.FilePath, ext)
		out = base + ".unpacked" + ext
	}
	opts := steamlessOptions{
		keepBindSection:     req.KeepBind,
		zeroDosStub:         req.ZeroDosStub,
		dontRealignSections: req.NoRealign,
		recalculateChecksum: req.RecalcChecksum,
		dumpPayload:         req.DumpPayload,
		dumpDrmp:            req.DumpDrmp,
		useExperimental:     req.Experimental,
		stripDsstext:        req.StripDsstext,
	}
	logFn := func(m string) {
		if a.app != nil {
			a.app.Event.Emit("steamless:log", m)
		}
	}
	if inPlace {
		backup := req.FilePath + ".original"
		if !fileExists(backup) {
			if err := copyFile(req.FilePath, backup); err != nil {
				logFn(fmt.Sprintf("[!] 备份原文件失败: %v", err))
			}
		}
	}
	variant, written, err := steamlessUnpack(req.FilePath, out, opts, logFn)
	if err != nil {
		return SteamlessResult{Success: false, Message: err.Error()}
	}
	return SteamlessResult{
		Success:    true,
		Variant:    variant,
		Message:    fmt.Sprintf("脱壳成功（%s）：\n%s", variant, written),
		OutputPath: written,
	}
}

// SteamlessLaunch 免 Steam 直接启动已脱壳的 exe（SteamStub 已被移除，无需 Steam 客户端）。
func (a *App) SteamlessLaunch(path string) SteamlessResult {
	if path == "" {
		return SteamlessResult{Success: false, Message: "未指定可执行文件"}
	}
	if !fileExists(path) {
		return SteamlessResult{Success: false, Message: "文件不存在: " + path}
	}
	cmd := exec.Command(path)
	cmd.Dir = filepath.Dir(path)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: false}
	if err := cmd.Start(); err != nil {
		return SteamlessResult{Success: false, Message: fmt.Sprintf("启动失败: %v", err)}
	}
	return SteamlessResult{
		Success:    true,
		Message:    fmt.Sprintf("已免 Steam 启动: %s (PID %d)", filepath.Base(path), cmd.Process.Pid),
		OutputPath: path,
	}
}

// logFnSafe 供 rebuildImportDirectory 在脱壳流程内安全输出（忽略 app 事件）。
func logFnSafe(m string) {
	fmt.Printf("%s\n", m)
}

// ── Goldberg Emulator (GBE) 支持 ───────────────────────────────────────────

// GoldbergRequest GBE模式请求参数
type GoldbergRequest struct {
	GamePath           string `json:"game_path"`
	AppID              string `json:"app_id"`
	UseExperimental    bool   `json:"use_experimental"`
	UseLocalSave       bool   `json:"use_local_save"`
	LocalSavePath      string `json:"local_save_path"`
	GenerateInterfaces bool   `json:"generate_interfaces"`
}

// GoldbergResult GBE模式返回结果
type GoldbergResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// GoldbergAvailable 检查Goldberg模拟器是否可用（内嵌DLL）
func (a *App) GoldbergAvailable() bool {
	// 检查是否有任何内嵌的Goldberg DLL可用
	return len(goldbergRegularX64) > 0 || len(goldbergRegularX86) > 0
}

// DetectSteamApiDll 检测游戏目录中的steam_api DLL
func (a *App) DetectSteamApiDll(gamePath string) []string {
	var results []string
	if gamePath == "" {
		return results
	}

	var searchDir string
	if info, err := os.Stat(gamePath); err == nil && !info.IsDir() {
		searchDir = filepath.Dir(gamePath)
	} else {
		searchDir = gamePath
	}

	// 检测steam_api.dll和steam_api64.dll
	apiFiles := []string{"steam_api.dll", "steam_api64.dll"}
	for _, api := range apiFiles {
		apiPath := filepath.Join(searchDir, api)
		if fileExists(apiPath) {
			results = append(results, api)
		}
	}

	return results
}

// ApplyGoldbergBypass 应用Goldberg模拟器绕过
func (a *App) ApplyGoldbergBypass(req GoldbergRequest) GoldbergResult {
	logFn := func(m string) {
		if a.app != nil {
			a.app.Event.Emit("gbe:log", m)
		}
	}

	if req.GamePath == "" {
		return GoldbergResult{Success: false, Message: "未选择游戏文件"}
	}

	// 确定目标目录
	var targetDir string
	if info, err := os.Stat(req.GamePath); err == nil && !info.IsDir() {
		targetDir = filepath.Dir(req.GamePath)
	} else {
		targetDir = req.GamePath
	}

	// 检测steam_api文件
	steamApis := a.DetectSteamApiDll(req.GamePath)
	if len(steamApis) == 0 {
		return GoldbergResult{Success: false, Message: "未检测到steam_api(64).dll"}
	}

	for _, apiName := range steamApis {
		apiPath := filepath.Join(targetDir, apiName)
		backupPath := apiPath + ".bak"

		// 备份原始DLL
		if !fileExists(backupPath) {
			if err := copyFile(apiPath, backupPath); err != nil {
				logFn(fmt.Sprintf("[!] 备份 %s 失败: %v", apiName, err))
				continue
			}
			logFn(fmt.Sprintf("[+] 已备份 %s -> %s.bak", apiName, apiName))
		}

		// 获取内嵌的Goldberg DLL数据
		var goldbergData []byte
		if apiName == "steam_api64.dll" {
			if req.UseExperimental {
				goldbergData = goldbergExperimentalX64
			} else {
				goldbergData = goldbergRegularX64
			}
		} else {
			if req.UseExperimental {
				goldbergData = goldbergExperimentalX86
			} else {
				goldbergData = goldbergRegularX86
			}
		}

		if len(goldbergData) == 0 {
			logFn(fmt.Sprintf("[!] 内嵌的 Goldberg DLL 不可用: %s", apiName))
			continue
		}

		// 写入Goldberg DLL
		if err := os.WriteFile(apiPath, goldbergData, 0644); err != nil {
			logFn(fmt.Sprintf("[!] 写入 %s 失败: %v", apiName, err))
			continue
		}
		logFn(fmt.Sprintf("[+] 已替换 %s 为 Goldberg 模拟器", apiName))
	}

	// 创建steam_settings目录
	settingsDir := filepath.Join(targetDir, "steam_settings")
	if !fileExists(settingsDir) {
		if err := os.MkdirAll(settingsDir, 0755); err != nil {
			logFn(fmt.Sprintf("[!] 创建 steam_settings 目录失败: %v", err))
		} else {
			logFn("[+] 已创建 steam_settings 目录")
		}
	}

	// 写入steam_appid.txt
	if req.AppID != "" {
		appIdPath := filepath.Join(settingsDir, "steam_appid.txt")
		if err := os.WriteFile(appIdPath, []byte(req.AppID), 0644); err != nil {
			logFn(fmt.Sprintf("[!] 写入 steam_appid.txt 失败: %v", err))
		} else {
			logFn(fmt.Sprintf("[+] 已写入 steam_appid.txt: %s", req.AppID))
		}
	}

	// 写入configs.user.ini（本地存档配置）
	if req.UseLocalSave && req.LocalSavePath != "" {
		configPath := filepath.Join(settingsDir, "configs.user.ini")
		configContent := fmt.Sprintf(`[user::saves]
local_save_path = %s
`, req.LocalSavePath)
		if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
			logFn(fmt.Sprintf("[!] 写入 configs.user.ini 失败: %v", err))
		} else {
			logFn(fmt.Sprintf("[+] 已配置本地存档路径: %s", req.LocalSavePath))
		}
	}

	// 生成steam_interfaces.txt（如果需要）
	if req.GenerateInterfaces {
		logFn("[*] 生成 steam_interfaces.txt...")
		// 从备份的原始DLL中提取接口信息
		for _, apiName := range steamApis {
			backupPath := filepath.Join(targetDir, apiName+".bak")
			if fileExists(backupPath) {
				interfaces := extractSteamInterfaces(backupPath)
				if len(interfaces) > 0 {
					interfacesPath := filepath.Join(settingsDir, "steam_interfaces.txt")
					content := strings.Join(interfaces, "\n") + "\n"
					if err := os.WriteFile(interfacesPath, []byte(content), 0644); err != nil {
						logFn(fmt.Sprintf("[!] 写入 steam_interfaces.txt 失败: %v", err))
					} else {
						logFn(fmt.Sprintf("[+] 已生成 steam_interfaces.txt (%d 个接口)", len(interfaces)))
					}
				}
			}
		}
	}

	logFn("[+] Goldberg 模拟器应用完成")
	return GoldbergResult{Success: true, Message: "Goldberg 模拟器已成功应用"}
}

// extractSteamInterfaces 从原始DLL中提取Steam接口信息
func extractSteamInterfaces(dllPath string) []string {
	// 常见的Steam接口名称列表
	interfaceNames := []string{
		"SteamClient",
		"SteamGameServer",
		"SteamGameServerStats",
		"SteamUser",
		"SteamFriends",
		"SteamUtils",
		"SteamMatchMaking",
		"SteamMatchMakingServers",
		"STEAMUSERSTATS_INTERFACE_VERSION",
		"STEAMAPPS_INTERFACE_VERSION",
		"SteamNetworking",
		"STEAMREMOTESTORAGE_INTERFACE_VERSION",
		"STEAMSCREENSHOTS_INTERFACE_VERSION",
		"STEAMHTTP_INTERFACE_VERSION",
		"STEAMUNIFIEDMESSAGES_INTERFACE_VERSION",
		"STEAMUGC_INTERFACE_VERSION",
		"STEAMAPPLIST_INTERFACE_VERSION",
		"STEAMMUSIC_INTERFACE_VERSION",
		"STEAMMUSICREMOTE_INTERFACE_VERSION",
		"STEAMHTMLSURFACE_INTERFACE_VERSION_",
		"STEAMINVENTORY_INTERFACE_V",
		"SteamController",
		"SteamMasterServerUpdater",
		"STEAMVIDEO_INTERFACE_V",
	}

	data, err := os.ReadFile(dllPath)
	if err != nil {
		return nil
	}

	var found []string
	for _, name := range interfaceNames {
		if bytes.Contains(data, []byte(name)) {
			found = append(found, name)
		}
	}
	return found
}

// getExecutableDir 获取可执行文件所在目录
func getExecutableDir() string {
	ex, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(ex)
}
