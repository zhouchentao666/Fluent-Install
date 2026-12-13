package app

// 最小化的 Steam 二进制 KeyValues（VDF）解析器。
//
// Steam 的 appcache/appinfo.vdf 与 appcache/stats/UserGameStatsSchema_*.bin
// 都是二进制 KeyValues。这里只实现只读解析，供成就 schema 与本地游戏名使用：
//   - UserGameStatsSchema_*.bin：直接以子节点列表开头；
//   - appinfo.vdf 的每个 entry payload：首字节为根节点类型，随后是根节点。
// 参考 Fluent-Steam-Lua 的 Services/SamApi/KeyValue.cs 与 Services/AppInfoVdf.cs。

import (
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
)

type kvType byte

const (
	kvNone       kvType = 0
	kvString     kvType = 1
	kvInt32      kvType = 2
	kvFloat32    kvType = 3
	kvPointer    kvType = 4
	kvWideString kvType = 5
	kvColor      kvType = 6
	kvUint64     kvType = 7
	kvEnd        kvType = 8
)

// kvNode is one node of a binary KeyValues tree. Container nodes (Type ==
// kvNone) carry Children; scalar nodes carry the value in the matching field.
type kvNode struct {
	Name     string
	Type     kvType
	Str      string
	Int      int64
	Uint     uint64
	Float    float32
	Children []*kvNode
}

// child returns the first child whose name matches case-insensitively.
func (n *kvNode) child(name string) *kvNode {
	if n == nil {
		return nil
	}
	for _, c := range n.Children {
		if strings.EqualFold(c.Name, name) {
			return c
		}
	}
	return nil
}

// childrenNamed returns every child matching name case-insensitively.
func (n *kvNode) childrenNamed(name string) []*kvNode {
	if n == nil {
		return nil
	}
	out := make([]*kvNode, 0, 4)
	for _, c := range n.Children {
		if strings.EqualFold(c.Name, name) {
			out = append(out, c)
		}
	}
	return out
}

func (n *kvNode) isString() bool {
	return n != nil && (n.Type == kvString || n.Type == kvWideString)
}

// strValue returns the node's string value, or "" for non-string nodes.
func (n *kvNode) strValue() string {
	if !n.isString() {
		return ""
	}
	return n.Str
}

// intValue returns the node's integer value (or def when not numeric).
func (n *kvNode) intValue(def int64) int64 {
	if n == nil {
		return def
	}
	switch n.Type {
	case kvString, kvWideString:
		if v, err := strconv.ParseInt(strings.TrimSpace(n.Str), 10, 64); err == nil {
			return v
		}
		return def
	case kvInt32, kvPointer, kvColor:
		return n.Int
	case kvUint64:
		return int64(n.Uint)
	case kvFloat32:
		return int64(n.Float)
	default:
		return def
	}
}

// boolValue treats non-zero integers and "1"/"true" strings as true.
func (n *kvNode) boolValue(def bool) bool {
	if n == nil {
		return def
	}
	switch n.Type {
	case kvString, kvWideString:
		v := strings.TrimSpace(strings.ToLower(n.Str))
		if v == "1" || v == "true" {
			return true
		}
		if v == "0" || v == "false" {
			return false
		}
		return def
	default:
		return n.intValue(0) != 0
	}
}

// localizedString picks a localized value from a display node such as
// display/name {"schinese" "..." "english" "..."}, falling back to embedded
// translations and finally the node's direct string value.
func (n *kvNode) localizedString(language string, def string) string {
	if n == nil {
		return def
	}
	if name := n.child(language).strValue(); name != "" {
		return name
	}
	if !strings.EqualFold(language, "english") {
		if name := n.child("tchinese").strValue(); name != "" {
			return name
		}
		if name := n.child("english").strValue(); name != "" {
			return name
		}
	}
	if v := n.strValue(); v != "" {
		return v
	}
	return def
}

// kvReader is a bounds-checked cursor over a binary KeyValues payload.
type kvReader struct {
	data []byte
	pos  int
	keys []string // V41 string table; nil means inline null-terminated keys
}

func (r *kvReader) remaining() int { return len(r.data) - r.pos }

func (r *kvReader) u8() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, fmt.Errorf("kv: unexpected end of data")
	}
	b := r.data[r.pos]
	r.pos++
	return b, nil
}

func (r *kvReader) u32() (uint32, error) {
	if r.remaining() < 4 {
		return 0, fmt.Errorf("kv: unexpected end of data")
	}
	v := binary.LittleEndian.Uint32(r.data[r.pos:])
	r.pos += 4
	return v, nil
}

func (r *kvReader) u64() (uint64, error) {
	if r.remaining() < 8 {
		return 0, fmt.Errorf("kv: unexpected end of data")
	}
	v := binary.LittleEndian.Uint64(r.data[r.pos:])
	r.pos += 8
	return v, nil
}

func (r *kvReader) cstring() (string, error) {
	start := r.pos
	for r.pos < len(r.data) {
		if r.data[r.pos] == 0 {
			s := string(r.data[start:r.pos])
			r.pos++
			return s, nil
		}
		r.pos++
	}
	return "", fmt.Errorf("kv: unterminated string")
}

func (r *kvReader) wstring() (string, error) {
	units := make([]uint16, 0, 16)
	for {
		if r.remaining() < 2 {
			return "", fmt.Errorf("kv: unterminated wide string")
		}
		u := binary.LittleEndian.Uint16(r.data[r.pos:])
		r.pos += 2
		if u == 0 {
			return string(utf16.Decode(units)), nil
		}
		units = append(units, u)
	}
}

func (r *kvReader) key() (string, error) {
	if r.keys == nil {
		return r.cstring()
	}
	index, err := r.u32()
	if err != nil {
		return "", err
	}
	if int(index) >= len(r.keys) {
		return "", fmt.Errorf("kv: key index %d out of range", index)
	}
	return r.keys[index], nil
}

const kvMaxDepth = 128

// parseKVChildren reads nodes until an End marker.
func parseKVChildren(r *kvReader, depth int) ([]*kvNode, error) {
	if depth > kvMaxDepth {
		return nil, fmt.Errorf("kv: nesting too deep")
	}
	nodes := make([]*kvNode, 0, 16)
	for {
		t, err := r.u8()
		if err != nil {
			return nil, err
		}
		if kvType(t) == kvEnd {
			return nodes, nil
		}
		node, err := parseKVNodeBody(r, kvType(t), depth)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, node)
	}
}

// parseKVNode reads one node including its key.
func parseKVNode(r *kvReader, depth int) (*kvNode, error) {
	t, err := r.u8()
	if err != nil {
		return nil, err
	}
	if kvType(t) == kvEnd {
		return nil, fmt.Errorf("kv: unexpected end marker")
	}
	return parseKVNodeBody(r, kvType(t), depth)
}

func parseKVNodeBody(r *kvReader, t kvType, depth int) (*kvNode, error) {
	name, err := r.key()
	if err != nil {
		return nil, err
	}
	node := &kvNode{Name: name, Type: t}
	switch t {
	case kvNone:
		node.Children, err = parseKVChildren(r, depth+1)
		if err != nil {
			return nil, err
		}
	case kvString:
		node.Str, err = r.cstring()
	case kvWideString:
		node.Str, err = r.wstring()
	case kvInt32:
		var v uint32
		v, err = r.u32()
		node.Int = int64(int32(v))
	case kvFloat32:
		var v uint32
		v, err = r.u32()
		node.Float = math.Float32frombits(v)
	case kvPointer, kvColor:
		var v uint32
		v, err = r.u32()
		node.Int = int64(v)
	case kvUint64:
		node.Uint, err = r.u64()
	default:
		err = fmt.Errorf("kv: unsupported node type %d", t)
	}
	if err != nil {
		return nil, err
	}
	return node, nil
}

// parseKVTree parses a complete binary KeyValues payload (schema files start
// directly with a node list).
func parseKVTree(data []byte) (*kvNode, error) {
	r := &kvReader{data: data}
	children, err := parseKVChildren(r, 0)
	if err != nil {
		return nil, err
	}
	return &kvNode{Type: kvNone, Children: children}, nil
}
