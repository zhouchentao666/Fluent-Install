package app

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
)

// peImageInfo holds the few PE header facts the online launcher needs.
type peImageInfo struct {
	Is64        bool
	ExportNames map[string]struct{}
}

// readPEImageInfo parses a PE file's headers and export name table without
// loading the image into the current process.
//
// The previous implementation used LoadLibraryEx(..., LOAD_LIBRARY_AS_DATAFILE)
// followed by GetProcAddress. Windows forbids GetProcAddress on datafile
// mappings, so the scan always failed and DLL-injection online mode could
// never find a usable Steam API module. Parsing the export directory directly
// avoids that trap and never runs third-party DllMain code while scanning.
func readPEImageInfo(path string) (*peImageInfo, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 0x40 || data[0] != 'M' || data[1] != 'Z' {
		return nil, fmt.Errorf("not a PE file")
	}

	ntOffset := int(binary.LittleEndian.Uint32(data[0x3c:0x40]))
	if ntOffset <= 0 || ntOffset+0x18+2 > len(data) {
		return nil, fmt.Errorf("invalid PE header offset")
	}
	if !bytes.Equal(data[ntOffset:ntOffset+4], []byte{'P', 'E', 0, 0}) {
		return nil, fmt.Errorf("missing PE signature")
	}

	coff := ntOffset + 4
	if coff+20 > len(data) {
		return nil, fmt.Errorf("truncated COFF header")
	}
	numberOfSections := int(binary.LittleEndian.Uint16(data[coff+2 : coff+4]))
	sizeOfOptionalHeader := int(binary.LittleEndian.Uint16(data[coff+16 : coff+18]))
	optional := coff + 20
	if optional+2 > len(data) {
		return nil, fmt.Errorf("truncated optional header")
	}

	magic := binary.LittleEndian.Uint16(data[optional : optional+2])
	info := &peImageInfo{ExportNames: map[string]struct{}{}}
	var dataDirOffset int
	switch magic {
	case 0x10b: // PE32
		dataDirOffset = optional + 96
	case 0x20b: // PE32+
		info.Is64 = true
		dataDirOffset = optional + 112
	default:
		return nil, fmt.Errorf("unknown optional header magic 0x%x", magic)
	}
	if dataDirOffset+8 > len(data) {
		return nil, fmt.Errorf("missing data directories")
	}

	exportRVA := binary.LittleEndian.Uint32(data[dataDirOffset : dataDirOffset+4])
	if exportRVA == 0 {
		return info, nil
	}

	sectionTable := optional + sizeOfOptionalHeader
	type section struct {
		va, vsize, raw, rawSize uint32
	}
	sections := make([]section, 0, numberOfSections)
	for i := 0; i < numberOfSections; i++ {
		off := sectionTable + i*40
		if off+40 > len(data) {
			break
		}
		sections = append(sections, section{
			vsize:   binary.LittleEndian.Uint32(data[off+8 : off+12]),
			va:      binary.LittleEndian.Uint32(data[off+12 : off+16]),
			rawSize: binary.LittleEndian.Uint32(data[off+16 : off+20]),
			raw:     binary.LittleEndian.Uint32(data[off+20 : off+24]),
		})
	}
	rvaToOffset := func(rva uint32) (int, bool) {
		for _, s := range sections {
			if rva >= s.va && rva < s.va+s.vsize {
				delta := rva - s.va
				if delta >= s.rawSize {
					return 0, false
				}
				off := int(s.raw + delta)
				if off < 0 || off >= len(data) {
					return 0, false
				}
				return off, true
			}
		}
		return 0, false
	}

	exportOff, ok := rvaToOffset(exportRVA)
	if !ok || exportOff+40 > len(data) {
		return info, nil
	}
	numberOfNames := int(binary.LittleEndian.Uint32(data[exportOff+24 : exportOff+28]))
	namesRVA := binary.LittleEndian.Uint32(data[exportOff+32 : exportOff+36])
	namesOff, ok := rvaToOffset(namesRVA)
	if !ok {
		return info, nil
	}
	// Guard against corrupted files claiming an absurd number of exports.
	if numberOfNames < 0 || numberOfNames > 100000 {
		return info, nil
	}
	for i := 0; i < numberOfNames; i++ {
		entry := namesOff + i*4
		if entry+4 > len(data) {
			break
		}
		nameRVA := binary.LittleEndian.Uint32(data[entry : entry+4])
		nameOff, ok := rvaToOffset(nameRVA)
		if !ok {
			continue
		}
		end := bytes.IndexByte(data[nameOff:], 0)
		if end < 0 {
			continue
		}
		info.ExportNames[string(data[nameOff:nameOff+end])] = struct{}{}
	}
	return info, nil
}

// peHasExport reports whether the PE file at path exports the given symbol.
func peHasExport(path, exportName string) bool {
	info, err := readPEImageInfo(path)
	if err != nil {
		return false
	}
	_, ok := info.ExportNames[exportName]
	return ok
}

// peIs64Bit reports whether the PE file is a 64-bit image.
func peIs64Bit(path string) (bool, error) {
	info, err := readPEImageInfo(path)
	if err != nil {
		return false, err
	}
	return info.Is64, nil
}
