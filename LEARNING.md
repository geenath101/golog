# Learning notes: Go memory layout and runtime

Notes from debugging `slog.Value` in Delve. The hands-on part is
[`layout_test.go`](layout_test.go). Run it with `go test -v -run TestLayout`,
or step through it in Delve and stop on the lines marked `BREAK`.

## The shapes to remember (64-bit)

| Type | Size | Layout | Runtime source |
|---|---|---|---|
| `string` | 16 B | `{data *byte, len int}` | `$GOROOT/src/runtime/string.go` (`stringStruct`) |
| `[]T` | 24 B | `{data *T, len int, cap int}` | `$GOROOT/src/runtime/slice.go` (`slice`) |
| `any` / `interface{}` | 16 B | `{typ *_type, data unsafe.Pointer}` | `$GOROOT/src/runtime/runtime2.go` (`eface`) |
| interface with methods | 16 B | `{tab *itab, data unsafe.Pointer}` | `$GOROOT/src/runtime/runtime2.go` (`iface`), `$GOROOT/src/internal/abi/iface.go` (`ITab`) |
| `slog.Value` | 24 B | `{num uint64, any any}` | `$GOROOT/src/log/slog/value.go` |

Delve prints interfaces as `StaticType(DynamicType) value`, e.g.
`interface {}([]log/slog.Attr) [...]`: the field is declared `any` and
currently holds a `[]slog.Attr`.

To see a `slog.Value` as a string in Delve:

```
(dlv) call someValue.String()
```

## Reading list

### General computer science (applies to every language)

- **Computer Systems: A Programmer's Perspective**, Bryant & O'Hallaron.
  <https://csapp.cs.cmu.edu/>. Chapters 2–3 (data representation, machine-level
  programs) and 9 (virtual memory) are the most relevant.
- **Crafting Interpreters**, Robert Nystrom (free online).
  <https://craftinginterpreters.com/>. Part III builds a runtime in C; the
  "Types of Values" chapter builds the same tagged-union trick `slog.Value` uses.

### Go-specific

1. Go blog, short and official:
   - Go Slices: usage and internals: <https://go.dev/blog/slices-intro>
   - Strings, bytes, runes and characters in Go: <https://go.dev/blog/strings>
   - The Laws of Reflection (the best explanation of what an interface value holds): <https://go.dev/blog/laws-of-reflection>
2. Russ Cox's diagrams of strings, slices and interfaces in memory. They're from
   2009, so some details have changed (small values are no longer stored inline
   in interfaces), but the mental model holds:
   - Go Data Structures: <https://research.swtch.com/godata>
   - Go Data Structures: Interfaces: <https://research.swtch.com/interfaces>
3. A Guide to the Go Garbage Collector (stack vs heap, escape analysis, GC
   tuning): <https://go.dev/doc/gc-guide>
4. Books:
   - *Learning Go*, Jon Bodner: the pointers/memory chapter works well for Java developers.
   - *100 Go Mistakes and How to Avoid Them*, Teiva Harsanyi: runtime details explained through real bugs.

### Seeing it yourself

- `unsafe.Sizeof(x)` and `unsafe.Offsetof(s.f)`: sizes and field offsets.
- `go build -gcflags=-m ./...`: the compiler reports which values escape to the heap and why.
- Delve: `print`, `call x.String()`, and `x` (examine raw memory) to follow pointers.
- Java side: JOL (Java Object Layout), <https://github.com/openjdk/jol>, prints
  the real layout of Java objects. It's useful for comparing a Java `String` with a Go string.

## Delve cheat sheet

Delve shows the runtime view: real values, the actual call path and the
memory layout. Use it alongside "go to definition" into the standard library
source, which shows why the code behaves that way.

### Commands to learn first

All of these were tested against this repo with Go 1.25 (`gologger.go:68` is
the `return h.Handler.Handle(ctx, r)` line).

| Goal | Command | Example in this repo |
|---|---|---|
| Debug one test | `dlv test -- -test.run Name` | `dlv test -- -test.run TestContext_BranchesDoNotLeak` |
| Break on a line | `b [name] file:line` | `b handle gologger.go:68` |
| Break on a function | `b pkg.Func` | `b log/slog.(*JSONHandler).Handle`, `b context.WithValue` |
| Run to the next breakpoint | `c` | |
| Step over / into / out | `n` / `s` / `so` | `s` on line 68 goes into the JSONHandler |
| Who called this? | `bt`, then `frame N` or `up` / `down` | Shows Logger → contextHandler → JSONHandler |
| See variables | `locals`, `args`, `p expr` | `p r.Message` |
| Dynamic type of an interface | `whatis expr` | `whatis h.Handler` → `Concrete type: *log/slog.JSONHandler` |
| Run a method | `call expr` | `call ctx.(*context.valueCtx).val.([]slog.Attr)[1].Value.String()` → `"bob"` |
| Stop only sometimes | `condition <name> expr` | `condition handle r.Message == "from B"` |
| Log calls without stopping | `trace pkg.Func` | `trace golog.AddContext` prints each call's args and return value |
| Start over | `r` | Keeps your breakpoints |
| Help | `help <command>` | |

Notes:
- Give conditional breakpoints a name (`b handle ...`) and use that name in
  `condition`. Delve's numeric IDs don't always match what you expect.
- Type assertions in expressions: write `slog.Attr`, not `log/slog.Attr`
  (the parser rejects the slash).
- `config max-string-len 500` stops long strings from being cut off.
- Your editor's debug panel runs Delve underneath (via DAP), so its Debug
  Console accepts the same expressions, including `call`.

### Things that are confusing at first

- **"Variable optimized away" / jumping lines:** `dlv test` and `dlv debug` build
  with optimizations off (`-gcflags='all=-N -l'`). An ordinary `go build` binary
  has been reshaped by the compiler: the compile-time vs runtime gap.
- **`<autogenerated>` frames:** compiler-made adapters, e.g.
  `(*contextHandler).Handle`, which unboxes the copy stored in the
  `slog.Handler` interface and calls the value-receiver method. Ignore them.
- **Raw structs such as `slog.Value`:** Delve shows memory as-is and never calls
  `String()` on its own. Use `call`.
- **Arguments at a function's first line** can show garbage (e.g. `0xbeef...`)
  before the function has set up its locals. Step once with `n`.
- **`__debug_bin*` files** are binaries your editor's debugger leaves behind;
  add `__debug_bin*` to `.gitignore`.

### Exercises (using this repo)

1. **Follow one log line from start to finish.** Break at
   `logger.InfoContext(ctxA, "from A")` in `TestContext_BranchesDoNotLeak`, then
   use `s` / `n` all the way to the JSON write. Run `bt` at each stop. Predict
   where you'll land before every step.
2. **Watch `With` re-wrap the handler.** Break in `contextHandler.WithAttrs` and
   run any test. Who calls it (`bt`)? What does `whatis h.Handler` say? You'll
   see `New()`'s own `.With(service, env)` arrive here.
3. **Why `AddContext` copies the slice.**
   `all := append(append([]slog.Attr{}, existing...), attrs...)`. Break after
   `ctxA` and `ctxB` are both created (`b gologger_test.go:112`) and check whether
   their `[]slog.Attr` share a backing array by comparing the address of element 0:
   `p &ctxA.(*context.valueCtx).val.([]slog.Attr)[0]` and the same for `ctxB`.
   Same address means the same array (see `sliceHeader` in `layout_test.go`).
   Then temporarily change the line to `append(existing, attrs...)`.
   Before checking, predict: do they share now? Would
   `TestContext_BranchesDoNotLeak` catch it? (Hint: it depends on `cap`.)
4. **Break on code you didn't write.** `b log/slog.(*Record).AddAttrs` or
   `b context.WithValue`, then `bt`. This is the quickest way to answer "who calls
   this, and with what?"

### Reference

- Delve CLI command reference: <https://github.com/go-delve/delve/tree/master/Documentation/cli>
