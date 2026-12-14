package golog

// layout_test.go: a hands-on tour of how Go lays out strings, slices,
// interfaces and slog.Value in memory. See LEARNING.md for the reading list.
//
// Run it:            go test -v -run TestLayout
// Step through it:   dlv test -- -test.run TestLayout_String
//                    (or use "debug test" in your editor), then set a
//                    breakpoint on any line marked BREAK and inspect the
//                    variables there.
//
// HOW IT WORKS: the runtime's own structs (runtime.stringStruct, runtime.slice,
// runtime.eface, runtime.iface, slog.Value) are private, so this file declares
// "mirror" structs with the same shape and uses unsafe.Pointer to view a
// real value through them. This is fine for learning. Never do it in
// production code: these layouts are internal details, and a future Go
// release could change them (if that happens, these tests will fail).

import (
	"fmt"
	"log/slog"
	"testing"
	"unsafe"
)

// ---- Mirror structs -------------------------------------------------------

// Same shape as runtime.stringStruct ($GOROOT/src/runtime/string.go).
type stringHeader struct {
	data *byte // first byte of the string
	len  int   // number of bytes (not runes!)
}

// Same shape as runtime.slice ($GOROOT/src/runtime/slice.go).
type sliceHeader struct {
	data unsafe.Pointer // first element of the backing array
	len  int
	cap  int
}

// Same shape as runtime.eface ($GOROOT/src/runtime/runtime2.go).
// This is what `any` / `interface{}` is: two words.
type eface struct {
	typ  unsafe.Pointer // *_type: which concrete type is inside
	data unsafe.Pointer // the value itself, or a pointer to a copy of it
}

// Same shape as runtime.iface: an interface that HAS methods.
// The first word is an itab (the type plus its method table: Go's "vtable").
type iface struct {
	tab  unsafe.Pointer // *itab
	data unsafe.Pointer
}

// Same leading fields as internal/abi.ITab ($GOROOT/src/internal/abi/iface.go).
type itabHeader struct {
	inter unsafe.Pointer // which interface (e.g. fmt.Stringer)
	typ   unsafe.Pointer // which concrete type (same pointer an eface would hold)
	hash  uint32
	fun   [1]uintptr // method pointers (variable length in reality)
}

// Same shape as slog.Value ($GOROOT/src/log/slog/value.go).
type slogValue struct {
	_   [0]func()
	num uint64
	any any
}

func requires64bit(t *testing.T) {
	t.Helper()
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the sizes checked in this file assume a 64-bit platform")
	}
}

// ---- Strings --------------------------------------------------------------

// A string is 16 bytes: a pointer plus a length. The bytes live elsewhere,
// and they are immutable, so substrings can share them without copying.
func TestLayout_String(t *testing.T) {
	requires64bit(t)

	s := "hello, gopher"
	sh := (*stringHeader)(unsafe.Pointer(&s))

	t.Logf("string %q: Sizeof=%d, data=%p, len=%d", s, unsafe.Sizeof(s), sh.data, sh.len)
	if unsafe.Sizeof(s) != 16 {
		t.Fatalf("string header should be 16 bytes, got %d", unsafe.Sizeof(s))
	}
	if sh.data != unsafe.StringData(s) || sh.len != len(s) {
		t.Fatal("mirror struct does not match unsafe.StringData/len")
	}

	// A substring is a NEW header pointing INTO THE SAME bytes. No copy.
	// (Java's String.substring has copied since Java 7u6. Go's never does.)
	sub := s[7:] // "gopher"
	subh := (*stringHeader)(unsafe.Pointer(&sub))
	offset := uintptr(unsafe.Pointer(subh.data)) - uintptr(unsafe.Pointer(sh.data))
	t.Logf("substring %q: data=%p (offset %d into the original), len=%d", sub, subh.data, offset, subh.len)
	if offset != 7 {
		t.Fatalf("substring should point 7 bytes into the original, got offset %d", offset)
	}

	// Pointer + length is all you need to rebuild a string. slog.Value does exactly this.
	rebuilt := unsafe.String(sh.data, sh.len) // BREAK: compare s, sub, sh, subh in the debugger
	if rebuilt != s {
		t.Fatalf("rebuilt %q, want %q", rebuilt, s)
	}
}

// ---- Slices ---------------------------------------------------------------

// A slice is 24 bytes: pointer, length, capacity. Several slices can share
// one backing array, until an append runs out of capacity and reallocates.
func TestLayout_Slice(t *testing.T) {
	requires64bit(t)

	a := make([]int, 3, 5) // len 3, room for 5
	ah := (*sliceHeader)(unsafe.Pointer(&a))
	t.Logf("a: Sizeof=%d, data=%p, len=%d, cap=%d", unsafe.Sizeof(a), ah.data, ah.len, ah.cap)
	if unsafe.Sizeof(a) != 24 {
		t.Fatalf("slice header should be 24 bytes, got %d", unsafe.Sizeof(a))
	}

	// Fits in capacity: b gets a new header but the SAME backing array.
	b := append(a, 4)
	bh := (*sliceHeader)(unsafe.Pointer(&b))
	t.Logf("b := append(a, 4): data=%p, len=%d, cap=%d (same array as a)", bh.data, bh.len, bh.cap)
	if bh.data != ah.data {
		t.Fatal("append within capacity should reuse the backing array")
	}
	b[0] = 99 // ...so writing through b is visible through a
	if a[0] != 99 {
		t.Fatalf("a[0] = %d, want 99 (shared array)", a[0])
	}

	// Exceeds capacity (4 + 2 > 5): the runtime allocates a NEW array and copies.
	c := append(b, 5, 6)
	ch := (*sliceHeader)(unsafe.Pointer(&c))
	t.Logf("c := append(b, 5, 6): data=%p, len=%d, cap=%d (new array)", ch.data, ch.len, ch.cap)
	if ch.data == ah.data {
		t.Fatal("append beyond capacity should allocate a new backing array")
	}
	c[0] = -1       // a and b are not affected any more
	if a[0] != 99 { // BREAK: compare a, b, c and their headers
		t.Fatalf("a[0] = %d, want 99 (c should have its own array)", a[0])
	}
}

// ---- Interfaces -----------------------------------------------------------

type celsius float64

func (c celsius) String() string { return fmt.Sprintf("%.1f°C", float64(c)) }

// An `any` is 16 bytes: (type pointer, data pointer). This is the
// interface{}(SomeType) pair that Delve prints.
func TestLayout_EmptyInterface(t *testing.T) {
	requires64bit(t)

	n := 42
	var x any = n
	xe := (*eface)(unsafe.Pointer(&x))
	t.Logf("any(int 42): Sizeof=%d, typ=%p, data=%p", unsafe.Sizeof(x), xe.typ, xe.data)
	if unsafe.Sizeof(x) != 16 {
		t.Fatalf("interface should be 16 bytes, got %d", unsafe.Sizeof(x))
	}

	// Storing a non-pointer value "boxes" a COPY of it. Changing n later does
	// not change x. (Small ints 0-255 aren't even allocated: the runtime points
	// at a static table, see staticuint64s in $GOROOT/src/runtime/iface.go.)
	n = 7
	if *(*int)(xe.data) != 42 {
		t.Fatal("interface should hold its own copy of the int")
	}

	// The type word identifies the dynamic type: same for every int, different for a string.
	var y any = 100000
	var z any = "hi"
	ye := (*eface)(unsafe.Pointer(&y))
	ze := (*eface)(unsafe.Pointer(&z))
	if ye.typ != xe.typ {
		t.Fatal("two ints in an interface should share the same type pointer")
	}
	if ze.typ == xe.typ {
		t.Fatal("a string and an int should have different type pointers")
	}

	// Pointers are stored DIRECTLY in the data word, with no box and no copy.
	p := &n
	var px any = p
	pxe := (*eface)(unsafe.Pointer(&px))
	t.Logf("any(*int): data=%p, the pointer itself is %p", pxe.data, p)
	if pxe.data != unsafe.Pointer(p) { // BREAK: look at x, y, z, px and their eface views
		t.Fatal("a pointer stored in an interface should be the data word itself")
	}
}

// An interface WITH methods uses an itab instead of a bare type pointer.
// The itab records (interface, concrete type, method table).
func TestLayout_InterfaceWithMethods(t *testing.T) {
	requires64bit(t)

	var s fmt.Stringer = celsius(21.5)
	si := (*iface)(unsafe.Pointer(&s))
	tab := (*itabHeader)(si.tab)
	t.Logf("fmt.Stringer(celsius): tab=%p (inter=%p, typ=%p, fun[0]=%#x), data=%p",
		si.tab, tab.inter, tab.typ, tab.fun[0], si.data)

	// The itab's type pointer is the same one an `any` would hold for celsius.
	var asAny any = celsius(0)
	if tab.typ != (*eface)(unsafe.Pointer(&asAny)).typ {
		t.Fatal("itab.typ should equal the eface type pointer for the same concrete type")
	}

	// The classic trap for Java developers: an interface holding a nil
	// pointer is NOT nil, because its type word is set.
	var nilPtr *celsius
	var s2 fmt.Stringer = nilPtr
	s2i := (*iface)(unsafe.Pointer(&s2))
	t.Logf("fmt.Stringer((*celsius)(nil)): tab=%p, data=%p, s2 == nil? %v", s2i.tab, s2i.data, s2 == nil)
	if s2 == nil || s2i.tab == nil || s2i.data != nil { // BREAK: compare s and s2
		t.Fatal("expected a non-nil interface wrapping a nil pointer")
	}
}

// ---- slog.Value: the thing that started all this -------------------------

// slog.Value is 24 bytes. For a string it stores the LENGTH in num and a
// *byte (type slog.stringptr) in any. For an int it stores the number itself
// in num and a slog.Kind in any.
func TestLayout_SlogValue(t *testing.T) {
	requires64bit(t)

	v := slog.StringValue("bob")
	sv := (*slogValue)(unsafe.Pointer(&v))
	t.Logf("slog.StringValue(\"bob\"): Sizeof=%d, num=%d, any=%T", unsafe.Sizeof(v), sv.num, sv.any)
	if unsafe.Sizeof(v) != 24 {
		t.Fatalf("slog.Value should be 24 bytes, got %d", unsafe.Sizeof(v))
	}
	if sv.num != 3 {
		t.Fatalf("num should hold the string length 3, got %d", sv.num)
	}

	// stringptr is a pointer type, so it sits directly in the interface's data word.
	// Pointer + length gives back the string. This is what Value.String() does.
	anyView := (*eface)(unsafe.Pointer(&sv.any))
	got := unsafe.String((*byte)(anyView.data), int(sv.num))
	t.Logf("rebuilt from (pointer=%p, len=%d): %q", anyView.data, sv.num, got)
	if got != "bob" {
		t.Fatalf("rebuilt %q, want %q", got, "bob")
	}

	// For numbers, num IS the value and any just records the Kind.
	iv := slog.IntValue(42)
	isv := (*slogValue)(unsafe.Pointer(&iv))
	kind, ok := isv.any.(slog.Kind)
	t.Logf("slog.IntValue(42): num=%d, any=%T(%v)", isv.num, isv.any, isv.any)
	if !ok || kind != slog.KindInt64 || isv.num != 42 { // BREAK: compare v and iv in the debugger
		t.Fatalf("IntValue: num=%d any=%v, want num=42 any=KindInt64", isv.num, isv.any)
	}
}

// ---- Struct padding (general CS: alignment) -------------------------------

// Fields are aligned to their size, so field order changes struct size.
// (The JVM reorders fields for you. Go keeps the order you write.)
type padded struct {
	a bool  // 1 byte + 7 bytes padding so b starts on an 8-byte boundary
	b int64 // 8 bytes
	c bool  // 1 byte + 7 bytes padding so the struct size is a multiple of 8
}

type packed struct {
	b int64 // 8 bytes
	a bool  // 1 byte
	c bool  // 1 byte + 6 bytes padding
}

func TestLayout_StructPadding(t *testing.T) {
	requires64bit(t)

	var p padded
	var q packed
	t.Logf("padded{bool,int64,bool}: Sizeof=%d, offsets a=%d b=%d c=%d",
		unsafe.Sizeof(p), unsafe.Offsetof(p.a), unsafe.Offsetof(p.b), unsafe.Offsetof(p.c))
	t.Logf("packed{int64,bool,bool}: Sizeof=%d, offsets b=%d a=%d c=%d",
		unsafe.Sizeof(q), unsafe.Offsetof(q.b), unsafe.Offsetof(q.a), unsafe.Offsetof(q.c))
	if unsafe.Sizeof(p) != 24 || unsafe.Sizeof(q) != 16 {
		t.Fatalf("got sizes %d and %d, want 24 and 16", unsafe.Sizeof(p), unsafe.Sizeof(q))
	}
}
