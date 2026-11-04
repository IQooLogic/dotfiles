# go-toolsmith: Build Reference

Reference for constructing Go source-code tools. Read the section for your chosen layer only.
Targets Go 1.26+ and current `golang.org/x/tools`.

**Table of Contents**
- [Decision Tree](#decision-tree)
- [§GoFix — modernizers, go:fix inline, custom fixers](#gofix)
- [§Codegen — x/tools commands](#codegen)
- [§AST — raw manipulation](#ast)
- [§Analysis — go/analysis framework](#analysis)
  - [§Analyzer Testing](#analyzer-testing)
  - [§Facts — cross-package analysis](#facts)
- [§Packages — go/packages loader](#packages)
- [§Pitfalls](#pitfalls)
- [§Recipes](#recipes)
- [§Imports Cheatsheet](#imports)

---

## Decision Tree {#decision-tree}

```
Want to INSPECT code?
├─ No type info needed           → §AST
├─ Needs type info               → §Analysis
├─ Cross-package understanding   → §Packages
├─ Property must cross packages  → §Analysis + §Facts (e.g. "reaches os/exec")
└─ Data-flow / pointer analysis  → §Analysis + buildssa pass

Want to REWRITE code?
├─ Modern-idiom upgrade          → §GoFix first — modernizers may already cover it
├─ Deprecating your own API      → §GoFix — //go:fix inline, no custom tool needed
├─ Custom rewrite, AST+printer   → §AST
├─ Import path changes           → §AST + astutil
└─ Large-scale, IDE-integrated   → §Analysis + SuggestedFix (run via go fix -fixtool)

Want to GENERATE code?
├─ iota enum String()            → §Codegen (stringer)
├─ Boilerplate / mocks           → §Codegen (go generate + custom tool)
└─ Type-safe wrappers            → §Packages (go/types introspection)
```

---

## §GoFix {#gofix}

Since Go 1.26, `go fix` is an analysis driver running the modernize suite. The old
cmd/fix rewrites (`context`, `gotypes`, `printerconfig`, `netipv6zone`) are gone.
Check here before writing a custom rewriter.

```bash
go fix -diff ./...              # dry run — always start here; non-zero exit on diff
go fix ./...                    # apply all
go fix -rangeint ./...          # one fixer only (-NAME selects, -NAME=false excludes)
go tool fix help                # list fixers
go tool fix help rangeint       # details for one fixer
```

Fixers only fire where the `go` directive in `go.mod` permits the newer feature.
Gate on exit code: overlapping fixes are skipped with `N of M fixes skipped (e.g. due to
conflicts)` and a non-zero exit even when no diff is printed — re-run to apply the rest.

| Fixer | What it does |
|-------|-------------|
| `any` | `interface{}` → `any` |
| `rangeint` | 3-clause `for i := 0; i < n; i++` → `for i := range n` |
| `minmax` | if/else → `min` / `max` |
| `mapsloop`, `slicescontains`, `slicessort`, `slicesbackward` | loops → `maps` / `slices` calls |
| `stringscut`, `stringscutprefix`, `stringsseq`, `stringsbuilder` | `strings` idiom upgrades |
| `waitgroupgo` | `wg.Add(1)` + `go` + `wg.Done()` → `wg.Go` |
| `testingcontext` | `context.WithCancel` in tests → `t.Context()` |
| `errorsastype` | `errors.As` → `errors.AsType[T]` |
| `newexpr` | helper-pointer funcs → `new(expr)` |
| `forvar` | drop redundant `x := x` in loops |
| `plusbuild` | remove obsolete `// +build` lines |
| `inline` | inline calls to functions/constants marked `//go:fix inline` |

### `//go:fix inline` — migrate callers of your own API

Mark a deprecated wrapper; `go fix` (and gopls) rewrites every call site to the body.

```go
// OldFunc returns x processed with default options.
//
// Deprecated: use NewFunc.
//
//go:fix inline
func OldFunc(x int) int { return NewFunc(x, defaultOpts) }

//go:fix inline
const OldLimit = NewLimit
```

Prefer this over a custom analyzer whenever the migration is "replace call with body".

### Custom fixers

Write a `go/analysis` analyzer with SuggestedFix (§Analysis), build it with
`singlechecker`/`multichecker`, then run it through the standard driver:

```bash
go fix -fixtool=$(which myfixer) -diff ./...
go fix -fixtool=$(which myfixer) ./...
```

`singlechecker.Main` and `multichecker.Main` speak the vet/fix `unit.cfg` protocol
automatically — the same binary works standalone, with `-vettool`, and with `-fixtool`.

---

## §Codegen {#codegen}

Track tools in `go.mod` (Go 1.24+) rather than `go install @latest` — versions are pinned
and reproducible:

```bash
go get -tool golang.org/x/tools/cmd/stringer
go tool stringer -help
```

| Tool | Purpose |
|------|---------|
| `stringer` | `String()` for `iota` types |
| `goimports` | Format + manage imports |
| `fiximports` | Fix import paths after package moves |
| `eg` | Example-based refactoring |
| `deadcode` | Report unreachable functions |
| `gopls` | Full LSP server — separate module `golang.org/x/tools/gopls` |

`gorename` and `guru` were removed from x/tools — use `gopls rename` and
`gopls references` / `gopls call_hierarchy` instead.

**stringer:**
```go
//go:generate go tool stringer -type=State -linecomment
type State int
const (
    Idle    State = iota // idle
    Running              // running
    Stopped              // stopped
)
```
Flags: `-type`, `-output`, `-linecomment`, `-trimprefix`, `-tags`

**goimports in CI** (after `go get -tool golang.org/x/tools/cmd/goimports`):
```bash
go tool goimports -l .                                        # check (CI)
go tool goimports -local github.com/yourorg/repo -w .         # fix with grouping
```

**go generate discipline:** generator `main` packages living inside the module tree must
be excluded from normal builds. The constraint must be alone on its line (no trailing
comment) and followed by a blank line:
```go
//go:build ignore

// tools/gen/main.go — run via go:generate only
package main
```

---

## §AST {#ast}

Use when: no type info needed, simple structural transforms, or prototyping before
promoting to `go/analysis`.

### Parse
```go
fset := token.NewFileSet()
f, err := parser.ParseFile(fset, "example.go", nil, parser.ParseComments|parser.SkipObjectResolution)
if err != nil {
    return fmt.Errorf("parse example.go: %w", err)
}
```

`parser.ParseDir` is deprecated — it ignores build tags. For whole packages use
§Packages (`NeedSyntax` without `NeedTypes` is cheap).

`SkipObjectResolution` skips the deprecated `ast.Object` resolver — faster, and nothing
in modern code should read `Ident.Obj`.

### Traverse

**`ast.Preorder`** — iterator, default for simple scans:
```go
for n := range ast.Preorder(f) {
    call, ok := n.(*ast.CallExpr)
    if !ok { continue }
    sel, ok := call.Fun.(*ast.SelectorExpr)
    if !ok { continue }
    if sel.Sel.Name == "OldFunc" {
        fmt.Println(fset.Position(call.Pos()))
    }
}
```

**`ast.Inspect`** — when you need to prune subtrees (return `false`):
```go
ast.Inspect(f, func(n ast.Node) bool {
    if _, ok := n.(*ast.FuncLit); ok { return false }   // skip closures
    // ...
    return true
})
```

**`ast.PreorderStack`** — when you need the ancestor path:
```go
ast.PreorderStack(f, nil, func(n ast.Node, stack []ast.Node) bool {
    if _, ok := n.(*ast.ReturnStmt); ok && len(stack) > 0 {
        // stack[len(stack)-1] is the parent
    }
    return true
})
```

**`ast.Walk`** — when exit hooks needed:
```go
type v struct{ fset *token.FileSet }
func (vis v) Visit(n ast.Node) ast.Visitor {
    if n == nil { return nil }   // exit hook
    if fn, ok := n.(*ast.FuncDecl); ok { fmt.Println(fn.Name.Name) }
    return vis
}
ast.Walk(v{fset}, f)
```

### Common node types
```
ast.File          whole file
ast.FuncDecl      func foo(...)
ast.FuncLit       func(...) { } anonymous
ast.CallExpr      foo(args...)
ast.SelectorExpr  pkg.Name
ast.Ident         bare identifier
ast.BasicLit      string / int / float literal
ast.AssignStmt    x := y  |  x = y
ast.ReturnStmt    return ...
ast.IfStmt        if cond { }
ast.RangeStmt     for k, v := range ...
ast.TypeSpec      type Foo struct { }
ast.IndexListExpr generic instantiation Foo[A, B]
ast.ImportSpec    import "pkg"
ast.GenDecl       var / const / type / import block
ast.Field         struct field or func parameter
```

### Rewrite + emit
```go
var buf bytes.Buffer
if err := format.Node(&buf, fset, f); err != nil {
    return fmt.Errorf("format example.go: %w", err)
}
if err := os.WriteFile("example.go", buf.Bytes(), 0o644); err != nil {
    return fmt.Errorf("write example.go: %w", err)
}
```

### Import manipulation
```go
astutil.AddImport(fset, f, "context")
astutil.DeleteImport(fset, f, "golang.org/x/net/context")
ast.SortImports(fset, f)
```

---

## §Analysis {#analysis}

Use when: type info required, integration with `go vet` / `go fix` / golangci-lint /
gopls, or auto-fix (SuggestedFix) needed. Correct default for any non-trivial analyzer.

### Skeleton
```go
var Analyzer = &analysis.Analyzer{
    Name:     "myanalyzer",
    Doc:      "reports uses of deprecated Foo API",
    URL:      "https://pkg.go.dev/github.com/myorg/myanalyzer",
    Requires: []*analysis.Analyzer{inspect.Analyzer},
    Run:      run,
}

func run(pass *analysis.Pass) (any, error) {
    insp := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
    for cur := range insp.Root().Preorder((*ast.CallExpr)(nil)) {
        call := cur.Node().(*ast.CallExpr)
        fn, ok := typeutil.Callee(pass.TypesInfo, call).(*types.Func)
        if !ok || fn.Pkg() == nil {   // Pkg() is nil for universe objects, e.g. error.Error
            continue
        }
        if fn.Pkg().Path() == "myorg/pkg" && fn.Name() == "OldFunc" {
            pass.Reportf(call.Pos(), "OldFunc is deprecated, use NewFunc instead")
        }
    }
    return nil, nil
}
```

### Inspector Cursor API

`inspector.Cursor` replaces `WithStack` / manual parent tracking:
```go
for cur := range insp.Root().Preorder((*ast.ReturnStmt)(nil)) {
    for enc := range cur.Enclosing((*ast.FuncDecl)(nil), (*ast.FuncLit)(nil)) {
        _ = enc.Node()   // innermost enclosing function
        break
    }
    parent := cur.Parent().Node()
    _ = parent
}
```

Other useful methods: `Children()`, `NextSibling()`, `ParentEdge()`, `FindNode(n)`,
`FindByPos(start, end)`. `insp.PreorderSeq(types...)` is the plain-node iterator.

### SuggestedFix
```go
pass.Report(analysis.Diagnostic{
    Pos: call.Pos(), End: call.End(),
    Message: "use NewFunc instead of OldFunc",
    SuggestedFixes: []analysis.SuggestedFix{{
        Message: "Replace with NewFunc",
        TextEdits: []analysis.TextEdit{{
            Pos: sel.Sel.Pos(), End: sel.Sel.End(),
            NewText: []byte("NewFunc"),
        }},
    }},
})
```

If the fix is "replace the call with the callee's body", use `//go:fix inline` (§GoFix)
instead of writing an analyzer.

### Runners
```go
singlechecker.Main(myanalyzer.Analyzer)
multichecker.Main(a1.Analyzer, a2.Analyzer)
```
Both work standalone, as `go vet -vettool=`, and as `go fix -fixtool=`.

### Built-in passes (`Requires`)
| Pass | Result type | Use for |
|------|------------|---------|
| `inspect.Analyzer` | `*inspector.Inspector` | Filtered traversal + Cursor — always include |
| `buildssa.Analyzer` | `*buildssa.SSA` | SSA / data-flow |
| `ctrlflow.Analyzer` | `*ctrlflow.CFGs` | Control flow graphs — `cfgs.FuncDecl(decl)` → `*cfg.CFG` |

### §Analyzer Testing {#analyzer-testing}

Use `analysistest`. Refuse hand-rolled AST comparison tests.

```go
func TestAnalyzer(t *testing.T) {
    analysistest.Run(t, analysistest.TestData(), myanalyzer.Analyzer, "mypackage")
}

func TestAnalyzerFixes(t *testing.T) {
    analysistest.RunWithSuggestedFixes(t, analysistest.TestData(), myanalyzer.Analyzer, "mypackage")
}
```

Test files use `// want` inline annotations:
```go
func bad() {
    pkg.OldFunc() // want `OldFunc is deprecated`
}
```

`RunWithSuggestedFixes` compares the fixed output against `example.go.golden` next to each
`example.go` in `testdata/src/mypackage/`.

**golangci-lint v2 registration (module plugin system):**

Plugin package in your analyzer module:
```go
package gclplugin

import (
    "github.com/golangci/plugin-module-register/register"
    "golang.org/x/tools/go/analysis"

    "github.com/myorg/myanalyzer"
)

func init() { register.Plugin("myanalyzer", New) }

type plugin struct{}

func New(settings any) (register.LinterPlugin, error) { return &plugin{}, nil }

func (*plugin) BuildAnalyzers() ([]*analysis.Analyzer, error) {
    return []*analysis.Analyzer{myanalyzer.Analyzer}, nil
}

func (*plugin) GetLoadMode() string { return register.LoadModeTypesInfo }
```

`.custom-gcl.yml` in the consuming repo:
```yaml
version: v2.15.0             # golangci-lint version to build — match the installed one
plugins:
  - module: github.com/myorg/myanalyzer
    import: github.com/myorg/myanalyzer/gclplugin
    version: v1.0.0          # or path: ../myanalyzer for local dev
```

Build and run — the result is a **separate binary** that replaces `golangci-lint`:
```bash
golangci-lint custom -v      # clones golangci-lint at `version`, adds the plugin, builds ./custom-gcl
./custom-gcl run ./...       # plain golangci-lint does NOT load module plugins
./custom-gcl linters | grep myanalyzer   # confirm registration
echo custom-gcl >> .gitignore
```
Needs network (clones golangci-lint, fetches modules). `path:` works via a `replace`
directive — rebuild after every analyzer change. Facts work inside the plugin.
Findings show as `(myanalyzer)`. Plain `golangci-lint run` in such a repo fails with
`plugin "myanalyzer" not found` (exit 3). `verify.sh` detects `.custom-gcl.yml` and runs
the custom binary instead; plugin findings are WARN (Step 4a), a missing binary is ACTION.

`.golangci.yml`:
```yaml
version: "2"
linters:
  enable: [myanalyzer]
  settings:
    custom:
      myanalyzer:
        type: module
        description: "Detects use of deprecated API"
        original-url: github.com/myorg/myanalyzer
```

### §Facts — cross-package analysis {#facts}

Use when an analyzer needs a property of functions/types in **other** packages — e.g.
"this function eventually calls `os/exec.Command`". The driver analyzes dependencies first
and hands their facts to dependents; no re-parsing of dependency source.

**Rules:**
- A fact is a pointer type with an `AFact()` method; list it in `FactTypes`.
- Implement `String()` — `analysistest` matches facts against `fmt.Sprint(fact)`.
- Facts are gob-encoded between packages (`go vet`, `go fix -fixtool`): keep fields
  exported and gob-friendly (no funcs, chans, or `types.Object` values).
- Export only for objects of the current package. Import works for any package's objects,
  including facts exported earlier in the same pass.
- Functions in one package are not visited in call order — iterate to a fixpoint.

**Recipe — handlers that reach `os/exec`:**
```go
// callsExec marks a function that reaches os/exec.Command, directly or via callees.
type callsExec struct{ Via string }

func (*callsExec) AFact()           {}
func (f *callsExec) String() string { return "callsExec via " + f.Via }

var Analyzer = &analysis.Analyzer{
    Name:      "execreach",
    Doc:       "reports HTTP handlers that reach os/exec.Command",
    Requires:  []*analysis.Analyzer{inspect.Analyzer},
    FactTypes: []analysis.Fact{new(callsExec)},
    Run:       run,
}

func run(pass *analysis.Pass) (any, error) {
    insp := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)

    // Static callees of every function declared in this package.
    callees := map[*types.Func][]*types.Func{}
    decls := map[*types.Func]*ast.FuncDecl{}
    for cur := range insp.Root().Preorder((*ast.FuncDecl)(nil)) {
        decl := cur.Node().(*ast.FuncDecl)
        fn, ok := pass.TypesInfo.Defs[decl.Name].(*types.Func)
        if !ok || decl.Body == nil {
            continue
        }
        decls[fn] = decl
        for c := range cur.Preorder((*ast.CallExpr)(nil)) {
            if callee := typeutil.StaticCallee(pass.TypesInfo, c.Node().(*ast.CallExpr)); callee != nil {
                callees[fn] = append(callees[fn], callee)
            }
        }
    }

    reaches := func(c *types.Func) bool {
        if c.Pkg() != nil && c.Pkg().Path() == "os/exec" &&
            (c.Name() == "Command" || c.Name() == "CommandContext") {
            return true
        }
        return pass.ImportObjectFact(c, new(callsExec)) // facts from deps and from this pass
    }

    // Fixpoint: functions within one package are not visited in call order.
    for changed := true; changed; {
        changed = false
        for fn, cs := range callees {
            if pass.ImportObjectFact(fn, new(callsExec)) {
                continue
            }
            if i := slices.IndexFunc(cs, reaches); i >= 0 {
                pass.ExportObjectFact(fn, &callsExec{Via: cs[i].FullName()})
                changed = true
            }
        }
    }

    for fn, decl := range decls {
        var fact callsExec
        if isHandler(fn.Signature()) && pass.ImportObjectFact(fn, &fact) {
            pass.Reportf(decl.Name.Pos(), "handler %s reaches os/exec.Command via %s", fn.Name(), fact.Via)
        }
    }
    return nil, nil
}

// isHandler reports whether sig is func(http.ResponseWriter, *http.Request).
func isHandler(sig *types.Signature) bool {
    p := sig.Params()
    if p.Len() != 2 || !isNamed(p.At(0).Type(), "net/http", "ResponseWriter") {
        return false
    }
    ptr, ok := types.Unalias(p.At(1).Type()).(*types.Pointer)
    return ok && isNamed(ptr.Elem(), "net/http", "Request")
}
```
`isNamed` is in §Pitfalls. Interface method calls have no static callee — this recipe
under-reports through interfaces; use `buildssa` + callgraph if that matters.

**Testing facts** — dependency packages under `testdata/src/`, all listed in `Run`:
```go
analysistest.Run(t, analysistest.TestData(), execreach.Analyzer, "lib", "app")
```
```go
// testdata/src/lib/lib.go
func Run(name string) error { return helper(name) } // want Run:"callsExec via lib.helper"

// testdata/src/app/app.go — fact and diagnostic on one line
func Handle(w http.ResponseWriter, r *http.Request) { // want Handle:"callsExec via lib.Run" `handler Handle reaches`
```
Package facts: `// want package:"…"`. Unmatched or unexpected facts fail the test.

Facts work unchanged under `go vet -vettool`, `go fix -fixtool`, gopls, and golangci-lint
module plugins.

---

## §Packages {#packages}

Use for standalone tools (not `go vet` passes) needing full type info across packages.

```go
cfg := &packages.Config{
    Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax |
          packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports,
}
pkgs, err := packages.Load(cfg, "./...")
if err != nil {
    return fmt.Errorf("load packages: %w", err)
}
if packages.PrintErrors(pkgs) > 0 {
    return errors.New("load packages: packages contain errors")
}
packages.Visit(pkgs, nil, func(pkg *packages.Package) {
    for _, f := range pkg.Syntax { /* f is *ast.File, full type info in pkg.TypesInfo */ }
})
```

`packages.Load` returns `err == nil` even when individual packages fail to parse or
type-check — always check `pkg.Errors` (or `PrintErrors`).

**Mode flags:**
```
NeedName        pkg.Name, pkg.PkgPath
NeedFiles       pkg.GoFiles (filenames)
NeedSyntax      pkg.Syntax ([]*ast.File)
NeedTypes       pkg.Types (*types.Package)
NeedTypesInfo   pkg.TypesInfo (*types.Info)  ← most commonly forgotten
NeedImports     pkg.Imports
NeedDeps        transitive dependencies
NeedModule      pkg.Module (path, version, go directive)
```

---

## §Pitfalls {#pitfalls}

**Never mutate shared AST nodes:**
```go
// BAD
call.Fun.(*ast.SelectorExpr).Sel.Name = "NewFunc"
// GOOD
call.Fun = &ast.SelectorExpr{X: sel.X, Sel: ast.NewIdent("NewFunc")}
```

**Always check position validity:**
```go
if !node.Pos().IsValid() { return }
pos := fset.Position(node.Pos())
```

**Comments need CommentMap after mutation:**
```go
cmap := ast.NewCommentMap(fset, f, f.Comments)
// ... mutate AST ...
f.Comments = cmap.Filter(f).Comments()
```

**`types.Object.Pkg()` can be nil** — universe objects (`error.Error`, `len`, `nil`)
have no package. Nil-check before `.Path()`.

**Aliases are real types (Go 1.23+):** `type X = pkg.T` is a `*types.Alias`, so a type
switch on `*types.Named` silently misses it. Call `types.Unalias` first:
```go
// BAD — false for an alias of http.Request
n, ok := t.(*types.Named)
// GOOD
n, ok := types.Unalias(t).(*types.Named)
```

**Match named types by package path + name, never by `String()`:**
```go
// isNamed reports whether t is the named type pkgPath.name, looking through aliases.
func isNamed(t types.Type, pkgPath, name string) bool {
    n, ok := types.Unalias(t).(*types.Named)
    if !ok {
        return false
    }
    obj := n.Obj()
    return obj.Pkg() != nil && obj.Pkg().Path() == pkgPath && obj.Name() == name
}
```
Compare types with `types.Identical` — never `==` or `.String()`.

**Generics:**
- `typeutil.Callee` / `StaticCallee` return the generic declaration — compare directly.
- `TypesInfo.Uses` on a method of an instantiated type (`l.Get()` with `l L[int]`) gives
  the *instantiated* method — compare `fn.Origin()` against the declaration.
- Type arguments: `pass.TypesInfo.Instances[ident].TypeArgs`.
- `(*types.TypeParam).Underlying()` is the constraint interface (`interface{~int}`), not
  a concrete type — handle `*types.TypeParam` before switching on underlying types.

**Skip generated files:** diagnostics there are noise and fixes get overwritten by the
next `go generate`:
```go
for _, f := range pass.Files {
    if ast.IsGenerated(f) {
        continue
    }
    // ...
}
```
With the inspector, build a skip-set once and test each node's file:
```go
generated := map[*token.File]bool{}
for _, f := range pass.Files {
    if ast.IsGenerated(f) {
        generated[pass.Fset.File(f.FileStart)] = true
    }
}
for cur := range insp.Root().Preorder((*ast.CallExpr)(nil)) {
    if generated[pass.Fset.File(cur.Node().Pos())] {
        continue
    }
    // ...
}
```

**Use `inspector.Inspector` not raw `ast.Walk` in analysis passes:**
`insp.Root().Preorder(types...)` pre-indexes by node type — significantly faster for
multi-file traversals. `ast.Inspect` in a `go/analysis` pass is a performance smell.

**Respect the file's Go version:** a fix that introduces newer syntax or stdlib symbols
must check `pass.TypesInfo.FileVersions[file]` — otherwise it breaks modules with an
older `go` directive.

---

## §Recipes {#recipes}

**Rename a call site:**
```go
for cur := range insp.Root().Preorder((*ast.CallExpr)(nil)) {
    call := cur.Node().(*ast.CallExpr)
    sel, ok := call.Fun.(*ast.SelectorExpr)
    if !ok { continue }
    if sel.Sel.Name != "OldName" || !isTargetPkg(pass, sel.X) { continue }
    pass.Report(analysis.Diagnostic{
        Pos: sel.Sel.Pos(), End: sel.Sel.End(), Message: "use NewName",
        SuggestedFixes: []analysis.SuggestedFix{{
            Message: "Rename to NewName",
            TextEdits: []analysis.TextEdit{{
                Pos: sel.Sel.Pos(), End: sel.Sel.End(), NewText: []byte("NewName"),
            }},
        }},
    })
}
```

**Detect ignored error return:**
```go
errorType := types.Universe.Lookup("error").Type()
for cur := range insp.Root().Preorder((*ast.ExprStmt)(nil)) {
    es := cur.Node().(*ast.ExprStmt)
    call, ok := es.X.(*ast.CallExpr)
    if !ok { continue }
    sig, ok := pass.TypesInfo.TypeOf(call.Fun).(*types.Signature)
    if !ok { continue }
    res := sig.Results()
    if res.Len() > 0 && types.Identical(res.At(res.Len()-1).Type(), errorType) {
        pass.Reportf(call.Pos(), "error return not checked")
    }
}
```

**Replace deprecated import:**
```go
for _, f := range pkg.Syntax {
    if astutil.DeleteImport(pkg.Fset, f, "old/path") {
        astutil.AddImport(pkg.Fset, f, "new/path")
    }
    ast.SortImports(pkg.Fset, f)
}
```

---

## §Imports Cheatsheet {#imports}

```go
"go/ast"                                         // node types, Preorder, PreorderStack
"go/token"                                       // FileSet, Pos
"go/parser"                                      // ParseFile
"go/types"                                       // type checker
"go/format"                                      // format.Node (printer)
"go/constant"                                    // constant values
"golang.org/x/tools/go/ast/astutil"              // AddImport, DeleteImport
"golang.org/x/tools/go/ast/inspector"            // fast filtered traversal, Cursor
"golang.org/x/tools/go/ast/edge"                 // Cursor.ParentEdge kinds
"golang.org/x/tools/go/types/typeutil"           // Callee, StaticCallee
"golang.org/x/tools/go/analysis"                 // Analyzer, Pass, Diagnostic
"golang.org/x/tools/go/analysis/passes/inspect"  // inspect pass
"golang.org/x/tools/go/analysis/singlechecker"   // single-analyzer main
"golang.org/x/tools/go/analysis/multichecker"    // multi-analyzer main
"golang.org/x/tools/go/analysis/unitchecker"     // vet/fix-tool-only main
"golang.org/x/tools/go/analysis/analysistest"    // test framework
"golang.org/x/tools/go/packages"                 // package loader
"golang.org/x/tools/go/ssa"                      // SSA IR
"github.com/golangci/plugin-module-register/register" // golangci-lint v2 plugin
```
