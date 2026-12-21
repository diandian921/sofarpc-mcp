package direct

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/diandian921/sofarpc-mcp/internal/javavalue"
)

const maxHessianDepth = 128

type typedObject struct {
	name       string
	fields     map[string]interface{}
	fieldTypes map[string]string
}

type writer struct {
	buf     []byte
	classes map[string]int
	depth   int
}

func newWriter() *writer {
	return &writer{buf: make([]byte, 0, 512), classes: map[string]int{}}
}

func (w *writer) bytes() []byte {
	return append([]byte(nil), w.buf...)
}

func (w *writer) writeValue(v interface{}) error {
	return w.writeValueWithType("", v)
}

func (w *writer) writeValueWithType(javaType string, v interface{}) error {
	w.depth++
	defer func() { w.depth-- }()
	if w.depth > maxHessianDepth {
		return fmt.Errorf("hessian nesting too deep")
	}
	if v == nil {
		w.buf = append(w.buf, 'N')
		return nil
	}
	switch x := v.(type) {
	case javavalue.TypedValue:
		return w.writeTypedValue(x)
	case *javavalue.TypedValue:
		if x == nil {
			w.buf = append(w.buf, 'N')
			return nil
		}
		return w.writeTypedValue(*x)
	}
	// Two scalar paths funnel into the same primitives: writeJavaScalar dispatches
	// on the declared Java type, writeUntypedScalar on the Go type when no type
	// directed the encoding. Containers are handled below.
	if handled, err := w.writeJavaScalar(javaType, v); handled || err != nil {
		return err
	}
	if handled, err := w.writeUntypedScalar(v); handled || err != nil {
		return err
	}
	switch x := v.(type) {
	case []string:
		items := make([]interface{}, len(x))
		for i := range x {
			items[i] = x[i]
		}
		// Hessian prefixes the element type with '[' for each array dimension.
		return w.writeList("[string", items)
	case map[string]interface{}:
		return w.writeMap("", x)
	case map[string]string:
		m := make(map[string]interface{}, len(x))
		for k, v := range x {
			m[k] = v
		}
		return w.writeMap("", m)
	case typedObject:
		return w.writeTypedObject(x)
	default:
		return fmt.Errorf("unsupported hessian value %T", v)
	}
}

// writeUntypedScalar encodes a Go-native scalar for the path where no declared
// Java type directed the encoding (writeJavaScalar did not handle it). It is the
// untyped sibling of writeJavaScalar — that dispatches on the declared Java type,
// this on the Go type — and both funnel into the same writeBool/writeInt/
// writeLong/writeDouble/writeString primitives, so tag encoding stays single-source.
// Returns handled=false for non-scalar values so the caller can try containers.
//
// Width policy: int32-and-narrower use the Hessian int tag, wider integers the
// long tag. An integral float64 collapses to long because a JSON number carries
// no int/float distinction — a value that must remain a Double reaches
// writeJavaScalar via its declared "double"/"Double" type and is always a double.
func (w *writer) writeUntypedScalar(v interface{}) (bool, error) {
	switch x := v.(type) {
	case bool:
		w.writeBool(x)
	case string:
		return true, w.writeString(x)
	case json.Number:
		return true, w.writeValue(numberValue(x))
	case int:
		w.writeInt(int64(x))
	case int8:
		w.writeInt(int64(x))
	case int16:
		w.writeInt(int64(x))
	case int32:
		w.writeInt(int64(x))
	case int64:
		w.writeLong(x)
	case uint:
		w.writeLong(int64(x))
	case uint8:
		w.writeLong(int64(x))
	case uint16:
		w.writeLong(int64(x))
	case uint32:
		w.writeLong(int64(x))
	case uint64:
		if x > math.MaxInt64 {
			return true, fmt.Errorf("uint64 out of range: %d", x)
		}
		w.writeLong(int64(x))
	case float32:
		w.writeDouble(float64(x))
	case float64:
		if math.Trunc(x) == x && x >= math.MinInt64 && x <= math.MaxInt64 {
			w.writeLong(int64(x))
		} else {
			w.writeDouble(x)
		}
	default:
		return false, nil
	}
	return true, nil
}

func (w *writer) writeTypedValue(value javavalue.TypedValue) error {
	switch value.Kind {
	case javavalue.KindObject:
		class := javavalue.BaseJavaType(value.JavaType)
		if class == "" {
			return fmt.Errorf("object javaType is required")
		}
		keys := sortedKeys(value.Fields)
		values := make([]interface{}, len(keys))
		fieldTypes := make(map[string]string, len(keys))
		for i, key := range keys {
			child := value.Fields[key]
			values[i] = child
			if child.JavaType != "" {
				fieldTypes[key] = child.JavaType
			}
		}
		return w.writeObjectWithTypes(class, keys, values, fieldTypes)
	case javavalue.KindList:
		class := javavalue.BaseJavaType(value.JavaType)
		if class == "" {
			class = "java.util.ArrayList"
		}
		items := make([]interface{}, len(value.Items))
		for i, item := range value.Items {
			items[i] = item
		}
		return w.writeList(class, items)
	case javavalue.KindMap:
		class := javavalue.BaseJavaType(value.JavaType)
		if class == "java.util.Map" || class == "java.util.HashMap" || class == "java.util.LinkedHashMap" {
			class = "java.util.LinkedHashMap"
		}
		return w.writeTypedMap(class, value.Entries)
	default:
		if value.Scalar == nil {
			w.buf = append(w.buf, 'N')
			return nil
		}
		if handled, err := w.writeJavaScalar(value.JavaType, value.Scalar); handled || err != nil {
			return err
		}
		return w.writeValueWithType("", value.Scalar)
	}
}

func (w *writer) writeTypedObject(obj typedObject) error {
	keys := sortedKeys(obj.fields)
	values := make([]interface{}, len(keys))
	for i, k := range keys {
		values[i] = obj.fields[k]
	}
	return w.writeObjectWithTypes(obj.name, keys, values, obj.fieldTypes)
}

func (w *writer) writeObject(class string, fields []string, values []interface{}) error {
	return w.writeObjectWithTypes(class, fields, values, nil)
}

func (w *writer) writeObjectWithTypes(class string, fields []string, values []interface{}, fieldTypes map[string]string) error {
	if len(fields) != len(values) {
		return fmt.Errorf("field/value mismatch for %s", class)
	}
	key := class + "\x00" + strings.Join(fields, "\x00")
	ref, ok := w.classes[key]
	if !ok {
		ref = len(w.classes)
		w.classes[key] = ref
		w.buf = append(w.buf, 'O')
		w.writeLenString(class)
		w.writeInt(int64(len(fields)))
		for _, f := range fields {
			if err := w.writeString(f); err != nil {
				return err
			}
		}
	}
	w.buf = append(w.buf, 'o')
	w.writeInt(int64(ref))
	for i, v := range values {
		if err := w.writeValueWithType(fieldTypes[fields[i]], v); err != nil {
			return err
		}
	}
	return nil
}

func (w *writer) writeMap(class string, values map[string]interface{}) error {
	w.buf = append(w.buf, 'M')
	if class != "" {
		w.writeType(class)
	}
	for _, k := range sortedKeys(values) {
		if err := w.writeString(k); err != nil {
			return err
		}
		if err := w.writeValue(values[k]); err != nil {
			return err
		}
	}
	w.buf = append(w.buf, 'z')
	return nil
}

func (w *writer) writeTypedMap(class string, entries []javavalue.MapEntry) error {
	w.buf = append(w.buf, 'M')
	if class != "" {
		w.writeType(class)
	}
	for _, entry := range entries {
		if err := w.writeTypedValue(entry.Key); err != nil {
			return err
		}
		if err := w.writeTypedValue(entry.Value); err != nil {
			return err
		}
	}
	w.buf = append(w.buf, 'z')
	return nil
}

func (w *writer) writeList(class string, values []interface{}) error {
	w.buf = append(w.buf, 'V')
	if class != "" {
		w.writeType(class)
	}
	w.writeLength(len(values))
	for _, v := range values {
		if err := w.writeValue(v); err != nil {
			return err
		}
	}
	w.buf = append(w.buf, 'z')
	return nil
}

func (w *writer) writeString(s string) error {
	n := utf16Length(s)
	encoded := hessianStringBytes(s)
	if n <= 0x1f {
		w.buf = append(w.buf, byte(n))
		w.buf = append(w.buf, encoded...)
		return nil
	}
	if n > math.MaxUint16 {
		return fmt.Errorf("string too long: %d", n)
	}
	w.buf = append(w.buf, 'S')
	w.writeUint16(uint16(n))
	w.buf = append(w.buf, encoded...)
	return nil
}

func (w *writer) writeLenString(s string) {
	encoded := hessianStringBytes(s)
	w.writeInt(int64(utf16Length(s)))
	w.buf = append(w.buf, encoded...)
}

func (w *writer) writeType(s string) {
	encoded := hessianStringBytes(s)
	w.buf = append(w.buf, 't')
	w.writeUint16(uint16(utf16Length(s)))
	w.buf = append(w.buf, encoded...)
}

func (w *writer) writeLength(n int) {
	if n >= 0 && n <= 0xff {
		w.buf = append(w.buf, 0x6e, byte(n))
		return
	}
	w.buf = append(w.buf, 'l')
	w.writeUint32(uint32(n))
}

func (w *writer) writeBool(b bool) {
	if b {
		w.buf = append(w.buf, 'T')
	} else {
		w.buf = append(w.buf, 'F')
	}
}

func (w *writer) writeInt(n int64) {
	w.buf = append(w.buf, 'I')
	w.writeUint32(uint32(int32(n)))
}

func (w *writer) writeLong(n int64) {
	w.buf = append(w.buf, 'L')
	w.writeUint64(uint64(n))
}

func (w *writer) writeDouble(n float64) {
	w.buf = append(w.buf, 'D')
	w.writeUint64(math.Float64bits(n))
}

func (w *writer) writeUint16(n uint16) {
	w.buf = append(w.buf, byte(n>>8), byte(n))
}

func (w *writer) writeUint32(n uint32) {
	w.buf = append(w.buf, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
}

func (w *writer) writeUint64(n uint64) {
	w.buf = append(w.buf,
		byte(n>>56), byte(n>>48), byte(n>>40), byte(n>>32),
		byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
}

func (w *writer) writeJavaScalar(javaType string, v interface{}) (bool, error) {
	if javavalue.IsByteArrayType(javaType) {
		b, ok := byteSliceValue(v)
		if !ok {
			return true, fmt.Errorf("cannot encode %T as %s", v, javaType)
		}
		return true, w.writeBytes(b)
	}
	base := javavalue.BaseJavaType(javaType)
	if base == "" {
		return false, nil
	}
	switch base {
	case "boolean", "java.lang.Boolean":
		b, ok := boolValue(v)
		if !ok {
			return true, fmt.Errorf("cannot encode %T as %s", v, base)
		}
		w.writeBool(b)
		return true, nil
	case "byte", "java.lang.Byte":
		n, ok := int64Value(v)
		if !ok || n < math.MinInt8 || n > math.MaxInt8 {
			return true, fmt.Errorf("cannot encode %v as %s", v, base)
		}
		w.writeInt(n)
		return true, nil
	case "short", "java.lang.Short":
		n, ok := int64Value(v)
		if !ok || n < math.MinInt16 || n > math.MaxInt16 {
			return true, fmt.Errorf("cannot encode %v as %s", v, base)
		}
		w.writeInt(n)
		return true, nil
	case "int", "java.lang.Integer":
		n, ok := int64Value(v)
		if !ok || n < math.MinInt32 || n > math.MaxInt32 {
			return true, fmt.Errorf("cannot encode %v as %s", v, base)
		}
		w.writeInt(n)
		return true, nil
	case "long", "java.lang.Long":
		n, ok := int64Value(v)
		if !ok {
			return true, fmt.Errorf("cannot encode %v as %s", v, base)
		}
		w.writeLong(n)
		return true, nil
	case "float", "java.lang.Float", "double", "java.lang.Double":
		n, ok := float64Value(v)
		if !ok {
			return true, fmt.Errorf("cannot encode %v as %s", v, base)
		}
		w.writeDouble(n)
		return true, nil
	case "char", "java.lang.Character", "java.lang.String":
		s, ok := stringValue(v)
		if !ok {
			return true, fmt.Errorf("cannot encode %T as %s", v, base)
		}
		return true, w.writeString(s)
	case "java.math.BigDecimal":
		s, ok := decimalString(v)
		if !ok {
			return true, fmt.Errorf("cannot encode %T as %s", v, base)
		}
		return true, w.writeTypedObject(typedObject{name: base, fields: map[string]interface{}{"value": s}})
	case "java.math.BigInteger":
		tv, ok := bigIntegerHandleValue(v)
		if !ok {
			return true, fmt.Errorf("cannot encode %v as %s", v, base)
		}
		return true, w.writeTypedValue(tv)
	case "java.time.LocalDate", "java.time.LocalDateTime", "java.time.LocalTime", "java.time.Instant":
		tv, ok := javaTimeHandleValue(base, v)
		if !ok {
			return true, fmt.Errorf("cannot encode %v as %s (expected ISO-8601 string)", v, base)
		}
		return true, w.writeTypedValue(tv)
	case "java.util.Date":
		n, ok := int64Value(v)
		if !ok {
			return true, fmt.Errorf("cannot encode %T as %s (expected epoch millis as number)", v, base)
		}
		w.writeDate(n)
		return true, nil
	default:
		return false, nil
	}
}

// writeDate 写 Hessian Date(tag 'd' + 8 bytes big-endian int64 epoch millis)。
// 对齐 hessian_reader.go:129 (case tag == 'L' || tag == 'd' → int64)。
//
// **只用于 java.util.Date**。 codex review (Date fix round):`java.sql.Date` /
// `java.sql.Time` / `java.sql.Timestamp` 虽然继承自 java.util.Date,但 Java Hessian
// 的 SqlDateDeserializer 反序列化 `d` tag 得到的 java.util.Date 实例时会 type-reject。
// SQL 子类型需要 wrapper-class 编码(类似 BigDecimal:typedObject{name: FQN, fields: {value}}),
// 留作 follow-up,等真有业务用到时再支持。
func (w *writer) writeDate(epochMillis int64) {
	w.buf = append(w.buf, 'd')
	w.writeUint64(uint64(epochMillis))
}

func (w *writer) writeBytes(b []byte) error {
	if len(b) <= 0x0f {
		w.buf = append(w.buf, byte(0x20+len(b)))
		w.buf = append(w.buf, b...)
		return nil
	}
	if len(b) > math.MaxUint16 {
		return fmt.Errorf("bytes too long: %d", len(b))
	}
	w.buf = append(w.buf, 'B')
	w.writeUint16(uint16(len(b)))
	w.buf = append(w.buf, b...)
	return nil
}

func numberValue(n json.Number) interface{} {
	s := n.String()
	if strings.ContainsAny(s, ".eE") {
		if f, err := n.Float64(); err == nil {
			return f
		}
		return s
	}
	if i, err := n.Int64(); err == nil {
		return i
	}
	if f, err := n.Float64(); err == nil {
		return f
	}
	return s
}

func utf16Length(s string) int {
	n := 0
	for _, r := range s {
		// Runes above the BMP encode as a UTF-16 surrogate pair (two units).
		if r > 0xffff {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func hessianStringBytes(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		if r <= 0xffff {
			out = appendHessianUTF8Unit(out, uint16(r))
			continue
		}
		hi, lo := utf16.EncodeRune(r)
		out = appendHessianUTF8Unit(out, uint16(hi))
		out = appendHessianUTF8Unit(out, uint16(lo))
	}
	return out
}

func appendHessianUTF8Unit(out []byte, unit uint16) []byte {
	switch {
	case unit < 0x80:
		return append(out, byte(unit))
	case unit < 0x800:
		return append(out, 0xc0|byte(unit>>6), 0x80|byte(unit&0x3f))
	default:
		return append(out,
			0xe0|byte(unit>>12),
			0x80|byte((unit>>6)&0x3f),
			0x80|byte(unit&0x3f))
	}
}

func int64Value(v interface{}) (int64, bool) {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i, true
		}
		if f, err := x.Float64(); err == nil && math.Trunc(f) == f && f >= math.MinInt64 && f <= math.MaxInt64 {
			return int64(f), true
		}
	case int:
		return int64(x), true
	case int8:
		return int64(x), true
	case int16:
		return int64(x), true
	case int32:
		return int64(x), true
	case int64:
		return x, true
	case uint:
		if uint64(x) <= math.MaxInt64 {
			return int64(x), true
		}
	case uint8:
		return int64(x), true
	case uint16:
		return int64(x), true
	case uint32:
		return int64(x), true
	case uint64:
		if x <= math.MaxInt64 {
			return int64(x), true
		}
	case float32:
		f := float64(x)
		if math.Trunc(f) == f && f >= math.MinInt64 && f <= math.MaxInt64 {
			return int64(f), true
		}
	case float64:
		if math.Trunc(x) == x && x >= math.MinInt64 && x <= math.MaxInt64 {
			return int64(x), true
		}
	case string:
		if i, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil {
			return i, true
		}
	}
	return 0, false
}

func float64Value(v interface{}) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case float32:
		return float64(x), true
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func boolValue(v interface{}) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		b, err := strconv.ParseBool(strings.TrimSpace(x))
		return b, err == nil
	default:
		return false, false
	}
}

func stringValue(v interface{}) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case json.Number:
		return x.String(), true
	case fmt.Stringer:
		return x.String(), true
	case bool:
		return strconv.FormatBool(x), true
	default:
		return "", false
	}
}

func decimalString(v interface{}) (string, bool) {
	switch x := v.(type) {
	case json.Number:
		return x.String(), true
	case string:
		return strings.TrimSpace(x), strings.TrimSpace(x) != ""
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(x), true
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	default:
		return "", false
	}
}

func byteSliceValue(v interface{}) ([]byte, bool) {
	switch x := v.(type) {
	case []byte:
		return append([]byte(nil), x...), true
	case []interface{}:
		out := make([]byte, len(x))
		for i, item := range x {
			n, ok := int64Value(item)
			if !ok || n < -128 || n > 255 {
				return nil, false
			}
			out[i] = byte(n)
		}
		return out, true
	case []int:
		out := make([]byte, len(x))
		for i, item := range x {
			if item < -128 || item > 255 {
				return nil, false
			}
			out[i] = byte(item)
		}
		return out, true
	default:
		return nil, false
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
