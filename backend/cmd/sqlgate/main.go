// sqlgate 是 19 号 M2 的 SQL 安全门禁：用 AST 判定「原生 SQL / 变量拼接进查询子句 / 裸 SQL 连接」。
//
// 规则（命中即失败，输出 文件:行号）：
//  1. 任意 .Raw( / .Exec( 调用；
//  2. .Scan( 调用：只允许 sc/scanner/rows/row/rs 这类接收者；
//  3. Query/QueryRow/QueryContext/QueryRowContext/Prepare：只允许 cmd/schema-export（结构快照工具）；
//  4. 查询子句方法（Where/WhereOr/Order/Group/Having/Select/Omit/Table/Joins/Distinct/Pluck/Not/Or）
//     的首个参数若是「变量拼接 / fmt.Sprintf / 函数形参直传 / 被 `+` 或 Sprintf 赋值的局部变量」即为违规；
//     字符串字面量视为常量 SQL（是否含 `?` 占位符由调用方保证，门禁不校验）；
//  5. Find/First/Take/Delete/Update 的第 2 个及之后参数：只拦变量拼接（+）、fmt.Sprintf、clause.Expr；
//     形参/变量作为绑定值直传（如 Update("ticket_chain_at", at)）放行——GORM 会把它当参数绑定，
//     不参与 SQL 文本拼接，属安全写法；
//  6. gorm.Expr(...) 与 clause.Expr{...} 原始表达式一律禁止。
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var clauseMethods = map[string]bool{
	"Where": true, "WhereOr": true, "Order": true, "Group": true, "Having": true,
	"Select": true, "Omit": true, "Table": true, "Joins": true, "Distinct": true,
	"Pluck": true, "Not": true, "Or": true,
}

var condMethods = map[string]bool{"Find": true, "First": true, "Take": true, "Delete": true, "Update": true}

var scanSafeReceivers = map[string]bool{"sc": true, "scanner": true, "rows": true, "row": true, "rs": true}

// dbLikeNames 判定接收者是否 GORM 连接/链式调用；用于避免把业务接口的 Order/Update 误判为查询子句。
var dbLikeNames = map[string]bool{
	"db": true, "tx": true, "base": true, "query": true, "q": true, "scope": true,
	"stmt": true, "conn": true, "session": true, "WithContext": true, "Session": true,
	"Model": true, "Table": true, "Omit": true, "Select": true, "Where": true,
	"Order": true, "Group": true, "Having": true, "Joins": true, "Limit": true,
	"Offset": true, "Unscoped": true, "Debug": true, "Clauses": true, "Preload": true,
}

type violation struct {
	pos  token.Position
	rule string
}

func main() {
	root := flag.String("root", ".", "扫描根目录（含 internal/ 与 cmd/）")
	flag.Parse()

	var out []violation
	for _, dir := range []string{"internal", "cmd"} {
		base := filepath.Join(*root, dir)
		if _, err := os.Stat(base); err != nil {
			continue
		}
		err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			out = append(out, checkFile(path)...)
			return nil
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "遍历失败:", err)
			os.Exit(1)
		}
	}
	if len(out) == 0 {
		fmt.Println("[通过] SQL 门禁（AST）：无原生 SQL、无变量拼接查询子句")
		return
	}
	sort.Slice(out, func(i, j int) bool { return out[i].pos.String() < out[j].pos.String() })
	for _, v := range out {
		fmt.Printf("%s: [违规] %s\n", v.pos, v.rule)
	}
	os.Exit(1)
}

func checkFile(path string) []violation {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return []violation{{pos: token.Position{Filename: path}, rule: "解析失败：" + err.Error()}}
	}
	var out []violation
	report := func(n ast.Node, rule string) {
		out = append(out, violation{pos: fset.Position(n.Pos()), rule: rule})
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		params := paramNames(fn)
		imports := fmtAliases(file)
		// 局部拼接变量同样视为「变量直传」：拦两步拼接（q := fmt.Sprintf(...); db.Where(q)）
		for name := range concatLocals(fn, imports) {
			params[name] = true
		}
		ctxi := &inspectCtx{
			params: params, types: paramTypes(fn), fmtAliases: imports,
			ginTypes: ginContextTypes(file), report: report,
		}
		ast.Inspect(fn, func(n ast.Node) bool {
			// 闭包里的形参（典型：gin 中间件返回的 func(c *gin.Context)）也要算进作用域，
			// 否则 c.Query(...) 会被误判成数据库连接的 Query。
			if lit, ok := n.(*ast.FuncLit); ok {
				scoped := ctxi.withFuncLit(lit)
				ast.Inspect(lit.Body, func(inner ast.Node) bool {
					if call, isCall := inner.(*ast.CallExpr); isCall {
						inspectCall(call, scoped, path)
					}
					return true
				})
				return false // 已经单独遍历过，别重复报
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			inspectCall(call, ctxi, path)
			return true
		})
	}
	return out
}

func inspectCall(call *ast.CallExpr, cx *inspectCtx, path string) {
	report := cx.report
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		if ident, isIdent := call.Fun.(*ast.Ident); isIdent && ident.Name == "Expr" {
			report(call, "禁止原始表达式 Expr(")
		}
		return
	}
	switch sel.Sel.Name {
	case "Raw", "Exec":
		report(call, "禁止原生语句 ."+sel.Sel.Name+"(")
	case "Scan":
		checkScanReceiver(call, sel, report)
	case "Query", "QueryRow", "QueryContext", "QueryRowContext", "Prepare":
		// 失效闭合：只有确认是 gin 上下文（`c.Query("type")`）才跳过，其余一律按裸 SQL 拦。
		// 之前按接收者名字白名单判断，导致 `s.raw.Query(...)`、`conn2.QueryRow(...)` 等被漏检。
		if !isGinContext(sel.X, cx.types, cx.ginTypes) {
			checkRawConn(call, sel.Sel.Name, path, report)
		}
	case "Expr":
		if pkg, isIdent := sel.X.(*ast.Ident); isIdent && pkg.Name == "gorm" {
			report(call, "禁止 gorm.Expr( 原始表达式")
		}
	default:
		if dbLike(sel.X) {
			checkClause(call, sel.Sel.Name, cx)
		}
	}
}

// checkScanReceiver 只放行 bufio.Scanner / sql.Rows 这类安全接收者。
func checkScanReceiver(call *ast.CallExpr, sel *ast.SelectorExpr, report func(ast.Node, string)) {
	if recv, ok := sel.X.(*ast.Ident); !ok || !scanSafeReceivers[recv.Name] {
		report(call, "禁止数据库 .Scan(（仅允许 sc/scanner/rows/row/rs）")
	}
}

// checkRawConn 裸 SQL 连接只允许结构快照工具使用。
func checkRawConn(call *ast.CallExpr, method, path string, report func(ast.Node, string)) {
	if !strings.Contains(filepath.ToSlash(path), "cmd/schema-export/") {
		report(call, "禁止手写 SQL 连接调用 ."+method+"(（仅 cmd/schema-export 例外）")
	}
}

// dbLike 判断接收者是否是 GORM 连接或链式调用（如 db、r.db、conn(...)、base.Where(...)）。
func dbLike(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.Ident:
		return dbLikeNames[v.Name]
	case *ast.SelectorExpr:
		return dbLikeNames[v.Sel.Name] || dbLike(v.X)
	case *ast.ParenExpr:
		return dbLike(v.X)
	case *ast.CallExpr:
		switch fun := v.Fun.(type) {
		case *ast.SelectorExpr:
			return dbLikeNames[fun.Sel.Name] || dbLike(fun.X)
		case *ast.Ident:
			return dbLikeNames[fun.Name]
		}
	}
	return false
}
