package main

import (
	"go/ast"
	"go/token"
	"strings"
)

// inspectCtx 把一次调用检查需要的上下文打包（参数污点集合、fmt 别名、报告函数）。
type inspectCtx struct {
	params     map[string]bool
	types      map[string]string // 形参名 → 类型文本（识别 gin.Context）
	fmtAliases map[string]bool
	ginTypes   map[string]bool // 代表 gin 上下文的类型文本（含别名）
	report     func(ast.Node, string)
}

// fmtAliases 收集 fmt 包的本地别名（`import f "fmt"` 时别名是 f），默认含 "fmt"。
func fmtAliases(file *ast.File) map[string]bool {
	out := map[string]bool{"fmt": true}
	for _, imp := range file.Imports {
		if imp.Path == nil || imp.Path.Value != `"fmt"` {
			continue
		}
		if imp.Name != nil && imp.Name.Name != "_" && imp.Name.Name != "." {
			out[imp.Name.Name] = true
		}
	}
	return out
}

// concatLocals 收集被「+ 拼接 / Sprintf / strings.Join / += 带变量」赋值的局部变量名，
// 用于拦两步拼接（q := fmt.Sprintf(...); db.Where(q)）。
// `+= " 常量"` 这类纯常量追加不标污点，避免误报参数化子句拼接。
func concatLocals(fn *ast.FuncDecl, fmtNames map[string]bool) map[string]bool {
	names := map[string]bool{}
	if fn.Body == nil {
		return names
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		unsafe := false
		if as.Tok == token.ADD_ASSIGN {
			// += 只在右侧含变量时才算污点（右侧纯字面量是拼接常量 SQL 片段，安全）
			for _, rhs := range as.Rhs {
				if hasIdent(rhs) {
					unsafe = true
				}
			}
		}
		for _, rhs := range as.Rhs {
			if isConcatExpr(rhs, fmtNames) {
				unsafe = true
			}
		}
		if !unsafe {
			return true
		}
		for _, lhs := range as.Lhs {
			if id, ok := lhs.(*ast.Ident); ok && id.Name != "_" {
				names[id.Name] = true
			}
		}
		return true
	})
	return names
}

// hasIdent 判断表达式里是否引用了变量/字段（含函数调用实参）。
func hasIdent(expr ast.Expr) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.BasicLit:
			return false
		case *ast.Ident:
			if v.Name != "nil" && v.Name != "true" && v.Name != "false" {
				found = true
			}
			return false
		}
		return true
	})
	return found
}

// isConcatExpr 判断表达式是否由字符串拼接 / Sprintf / strings.Join 得到。
func isConcatExpr(expr ast.Expr, fmtNames map[string]bool) bool {
	switch v := expr.(type) {
	case *ast.BinaryExpr:
		return v.Op == token.ADD
	case *ast.ParenExpr:
		return isConcatExpr(v.X, fmtNames)
	case *ast.CallExpr:
		sel, ok := v.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok {
			return false
		}
		if fmtNames[pkg.Name] && sel.Sel.Name == "Sprintf" {
			return true
		}
		return pkg.Name == "strings" && sel.Sel.Name == "Join"
	}
	return false
}

// withFuncLit 产出一个把闭包形参并入作用域的新上下文（原上下文不变）。
func (c *inspectCtx) withFuncLit(lit *ast.FuncLit) *inspectCtx {
	out := &inspectCtx{
		params:     map[string]bool{},
		types:      map[string]string{},
		fmtAliases: c.fmtAliases,
		ginTypes:   c.ginTypes,
		report:     c.report,
	}
	for k, v := range c.params {
		out.params[k] = v
	}
	for k, v := range c.types {
		out.types[k] = v
	}
	if lit.Type.Params != nil {
		for _, field := range lit.Type.Params.List {
			txt := typeText(field.Type)
			for _, name := range field.Names {
				out.params[name.Name] = true
				out.types[name.Name] = txt
			}
		}
	}
	return out
}

// paramTypes 收集函数形参的「名字 → 类型文本」，
// 用于区分 `c *gin.Context` 的 c.Query 与真正数据库连接的 Query（失效闭合，见 N2）。
func paramTypes(fn *ast.FuncDecl) map[string]string {
	out := map[string]string{}
	if fn.Type.Params == nil {
		return out
	}
	for _, field := range fn.Type.Params.List {
		txt := typeText(field.Type)
		for _, name := range field.Names {
			out[name.Name] = txt
		}
	}
	return out
}

// typeText 把 AST 类型节点还原成可比较的短文本。
func typeText(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.StarExpr:
		return "*" + typeText(v.X)
	case *ast.SelectorExpr:
		return typeText(v.X) + "." + v.Sel.Name
	case *ast.Ident:
		return v.Name
	case *ast.ParenExpr:
		return typeText(v.X)
	}
	return ""
}

// importPaths 收集「本地别名 → 导入路径」，用于识别 gin 的别名导入（如 import ginLib ".../gin"）。
func importPaths(file *ast.File) map[string]string {
	out := map[string]string{}
	for _, spec := range file.Imports {
		path := strings.Trim(spec.Path.Value, `"`)
		alias := ""
		if spec.Name != nil {
			alias = spec.Name.Name
		} else {
			parts := strings.Split(path, "/")
			alias = parts[len(parts)-1]
		}
		out[alias] = path
	}
	return out
}

// ginContextTypes 返回所有代表 gin 上下文的类型文本（含别名，如 "gin.Context"、"ginLib.Context"）。
func ginContextTypes(file *ast.File) map[string]bool {
	out := map[string]bool{}
	for alias, path := range importPaths(file) {
		if strings.HasSuffix(path, "gin-gonic/gin") {
			out[alias+".Context"] = true
		}
	}
	return out
}

// isGinContext 判断表达式是否是 gin 上下文形参（含别名导入的写法）。
func isGinContext(expr ast.Expr, types map[string]string, ginTypes map[string]bool) bool {
	id, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	txt := strings.TrimPrefix(types[id.Name], "*")
	return ginTypes[txt]
}

// paramNames 收集函数形参名：用于识别「用户输入直传查询子句」。
func paramNames(fn *ast.FuncDecl) map[string]bool {
	names := map[string]bool{}
	if fn.Type.Params == nil {
		return names
	}
	for _, field := range fn.Type.Params.List {
		for _, name := range field.Names {
			names[name.Name] = true
		}
	}
	return names
}

// checkClause 判定查询子句与条件方法的实参是否拼接了变量。
func checkClause(call *ast.CallExpr, method string, cx *inspectCtx) {
	switch {
	case clauseMethods[method]:
		if len(call.Args) > 0 && unsafeSQLArg(call.Args[0], cx) {
			cx.report(call, "禁止变量拼接进查询子句 ."+method+"(")
		}
	case condMethods[method]:
		// 条件/更新类方法的附加实参：变量本身是绑定值（安全），只有拼接/Sprintf/clause.Expr 才危险
		if len(call.Args) <= 1 {
			return
		}
		for _, arg := range call.Args[1:] {
			if unsafeConditionValue(arg, cx) {
				cx.report(call, "禁止变量拼接进查询条件 ."+method+"(")
				return
			}
		}
	}
}

// unsafeSQLArg 判断参数是否把变量拼进了 SQL：
// 字符串字面量（常量 SQL）与 map/struct 条件视为安全；变量拼接、Sprintf/Join、形参直传视为不安全。
func unsafeSQLArg(expr ast.Expr, cx *inspectCtx) bool {
	switch v := expr.(type) {
	case *ast.BasicLit:
		// 字符串字面量是常量 SQL：即使没有占位符也是安全的（如 "revoked_at IS NULL"）
		return false
	case *ast.CompositeLit:
		return isClauseExpr(v)
	case *ast.Ident:
		return cx.params[v.Name]
	case *ast.ParenExpr:
		return unsafeSQLArg(v.X, cx)
	case *ast.BinaryExpr:
		return v.Op == token.ADD || unsafeSQLArg(v.X, cx) || unsafeSQLArg(v.Y, cx)
	case *ast.CallExpr:
		// 只把 Sprintf / strings.Join 视为拼接；其它函数调用（如白名单归一化 normalizeOrder）视为安全，
		// 其内部拼接由该函数自身遵守本规则（门禁递归扫描整个包）。
		return isConcatExpr(v, cx.fmtAliases)
	}
	return false
}

// unsafeConditionValue 判定「条件/更新类方法」的附加实参是否把变量拼进 SQL。
func unsafeConditionValue(expr ast.Expr, cx *inspectCtx) bool {
	switch v := expr.(type) {
	case *ast.BinaryExpr:
		return v.Op == token.ADD
	case *ast.CompositeLit:
		return isClauseExpr(v)
	case *ast.ParenExpr:
		return unsafeConditionValue(v.X, cx)
	case *ast.CallExpr:
		return isConcatExpr(v, cx.fmtAliases)
	}
	return false
}

func isClauseExpr(lit *ast.CompositeLit) bool {
	sel, ok := lit.Type.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "clause" && sel.Sel.Name == "Expr"
}
