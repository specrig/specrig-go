package harness

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"

	waffle "github.com/ribora/waffle/container"
)

var (
	sqlDb        = waffle.TypeRef{Path: "github.com/ribora/sql", Name: "Db"}
	redisDb      = waffle.TypeRef{Path: "github.com/ribora/redis", Name: "Db"}
	grpcConn     = waffle.TypeRef{Path: "google.golang.org/grpc", Name: "ClientConnInterface"}
	pryLogger    = waffle.TypeRef{Path: "github.com/ribora/pry", Name: "Logger"}
	hiltonTracer = waffle.TypeRef{Path: "github.com/ribora/hilton", Name: "Provider"}
	consumer     = waffle.TypeRef{Path: "github.com/ribora/waffle/tools/scribus", Name: "Consumer"}
	publisher    = waffle.TypeRef{Path: "github.com/ribora/amqp", Name: "Publisher"}

	// By what builds it, not by its type: a service may narrow the transport to
	// a port of its own, interface{ http.RoundTripper }.
	neighbourTransport = "github.com/ribora/http/client.NewTransport"
)

// Every list holds Replacements fields: a type the container carries twice is
// filled twice.
type shape struct {
	Database     []string
	Dialect      *dialect
	Redis        []string
	Logger       []string
	Hilton       []string
	Consumer     []string
	Publisher    []string
	Dead         []conn
	Neighbours   []neighbour
	Grpc         wiring
	Http         []webCommand
	Variables    []variable
	Clients      []client
	Outbound     []outbound
	Commands     []string // getters of the commands a step may run itself
	CommandLists []string // getters of the di.Tags collections of commands
	Params       []param
	Imports      map[string]string // alias -> path, as the container file spells them

	paramImports map[string]string // alias -> path the params hook's result types need
}

// Each field is one container getter, not a list of members: the collection is
// a container field of its own, so the harness reads it whole and a tagged
// registration added later reaches the suite without an edit here.
type wiring struct {
	Handlers     string
	Interceptors string
	Stream       string
	Command      string
	Mux          string
	Global       string
	Routers      string
}

func (w wiring) Present() bool { return w.Handlers != "" || w.Mux != "" }

// One NewHttpCommand: Name is its field on Clients when the service has several.
type webCommand struct {
	Name string
	wiring
}

// The one command a single-command service serves the way it always has, on the
// container's own mux.
func (s shape) soleHttp() wiring {
	if len(s.Http) != 1 {
		return wiring{}
	}
	return s.Http[0].wiring
}

func (s shape) httpRecords() []map[string]string {
	if len(s.Http) < 2 {
		return nil
	}
	return records(s.Http, func(web webCommand) map[string]string {
		return map[string]string{"Name": web.Name, "Global": web.Global, "Routers": web.Routers}
	})
}

type conn struct {
	Field string
	Label string
}

// An HTTP neighbour's transport: Name is what a step calls it on App.
type neighbour struct {
	Field string
	Name  string
	Label string
}

func read(container waffle.Container, importPath string, seams []waffle.Seam) (shape, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, container.File, nil, parser.SkipObjectResolution|parser.ParseComments)
	if err != nil {
		return shape{}, err
	}
	out := shape{Imports: waffle.ImportAliases(file)}
	collections := collectionFields(file)
	built := constructors(file)
	body := waffle.InitAppWithBody(file)
	graph := readGraph(fset, file, body)
	types := map[string]waffle.TypeRef{}
	for _, seam := range seams {
		if seam.Composite() || collections[seam.Field] {
			continue
		}
		ref := seam.Types[0]
		types[seam.Field] = ref
		switch ref {
		case sqlDb:
			driver := graph.driver(seam.Field)
			found := dialectOf(driver)
			if found == nil {
				return shape{}, fmt.Errorf("%s builds %s with the driver %q, and sqltest has a "+
					"database for postgres, mysql and sqlite only", container.File, seam.Field, driver)
			}
			if out.Dialect != nil && out.Dialect != found {
				return shape{}, fmt.Errorf("%s builds one github.com/ribora/sql.Db for %s and another for %s, "+
					"and the harness fills every one with the same database", container.File, out.Dialect.Name, found.Name)
			}
			out.Dialect, out.Database = found, append(out.Database, seam.Field)
		case redisDb:
			out.Redis = append(out.Redis, seam.Field)
		case pryLogger:
			out.Logger = append(out.Logger, seam.Field)
		case hiltonTracer:
			out.Hilton = append(out.Hilton, seam.Field)
		case consumer:
			out.Consumer = append(out.Consumer, seam.Field)
		case publisher:
			out.Publisher = append(out.Publisher, seam.Field)
		case grpcConn:
			out.Dead = append(out.Dead, conn{Field: seam.Field})
		default:
			if built[seam.Field] == publisher.Path+".NewPublisher" {
				out.Publisher = append(out.Publisher, seam.Field)
			}
			// diogen adds " (Field)" when di.For groups the consumers of one transport.
			if constructor, _, _ := strings.Cut(built[seam.Field], " "); constructor == neighbourTransport {
				out.Neighbours = append(out.Neighbours, neighbour{Field: seam.Field, Name: neighbourName(seam.Field, ref, out.Imports)})
			}
		}
	}
	out.Outbound = grpcClients(file, types)
	out.Commands, out.CommandLists = commands(file, out.Imports)

	out.Params, out.paramImports, err = parameters(waffle.InitAppWith(file), out.Imports, container.Package, importPath)
	if err != nil {
		return shape{}, fmt.Errorf("%s: %w", container.File, err)
	}

	for i := range out.Dead {
		out.Dead[i].Label = graph.label(out.Dead[i].Field, types)
	}
	slices.SortFunc(out.Dead, func(a, b conn) int { return strings.Compare(a.Field, b.Field) })
	for i := range out.Neighbours {
		out.Neighbours[i].Label = graph.label(out.Neighbours[i].Field, types)
	}
	slices.SortFunc(out.Neighbours, func(a, b neighbour) int { return strings.Compare(a.Field, b.Field) })
	if out.Variables, err = graph.variables(out.filled(), moduleReads(".")); err != nil {
		return shape{}, err
	}

	fields := containerFields(file)
	out.Grpc = grpcCommand(body, fields)
	if out.Http, err = httpCommands(body, fields); err != nil {
		return shape{}, fmt.Errorf("%s: %w", container.File, err)
	}
	for _, web := range out.Http {
		if web.Routers == "" {
			return shape{}, fmt.Errorf("%s passes no []server.Router to NewHttpCommand: the http "+
				"command collects its routers now — register each one with di.Define(NewRouter, "+
				"di.Tag(http.RouterTag)) and regenerate the container", container.File)
		}
		if web.Global == "" {
			return shape{}, fmt.Errorf("%s passes no http.Global to NewHttpCommand: the global "+
				"middleware chain belongs to the server now, not to a router — regenerate the "+
				"container and take the middleware chain out of your routers", container.File)
		}
	}
	return out, nil
}

// Every NewHttpCommand, named by the container field it is stored in: a service
// deployed as several HTTP commands serves each in a process of its own.
func httpCommands(body *ast.BlockStmt, types map[string]string) ([]webCommand, error) {
	var out []webCommand
	if body == nil {
		return out, nil
	}
	ast.Inspect(body, func(n ast.Node) bool {
		block, ok := n.(*ast.BlockStmt)
		if !ok {
			return true
		}
		for i, stmt := range block.List {
			local, call, ok := definedBy(stmt, "NewHttpCommand")
			if !ok {
				continue
			}
			var web webCommand
			for _, arg := range call.Args {
				if name, ok := waffle.QualifiedBy(arg, "container"); ok {
					web.assign(name, types[name])
				}
			}
			web.Name = commandName(storedAs(block.List[i+1:], local, types, ""))
			out = append(out, web)
		}
		return true
	})
	if len(out) > 1 {
		seen := map[string]bool{}
		for _, web := range out {
			if web.Name == "" || seen[web.Name] {
				return nil, fmt.Errorf("NewHttpCommand is built %d times, and the fields it is "+
					"stored in do not tell the commands apart: wire each as a type of its own, "+
					"di.Wire[http.CustomerCommand](http.NewHttpCommand, ...)", len(out))
			}
			seen[web.Name] = true
		}
	}
	return out, nil
}

// `s := pkg.Constructor(...)`, as diogen writes every build.
func definedBy(stmt ast.Stmt, constructor string) (string, *ast.CallExpr, bool) {
	assign, ok := stmt.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) == 0 || len(assign.Rhs) != 1 {
		return "", nil, false
	}
	call, ok := assign.Rhs[0].(*ast.CallExpr)
	if !ok {
		return "", nil, false
	}
	if name, ok := waffle.QualifiedBy(call.Fun, ""); !ok || name != constructor {
		return "", nil, false
	}
	local, ok := assign.Lhs[0].(*ast.Ident)
	if !ok {
		return "", nil, false
	}
	return local.Name, call, true
}

// httpCustomerCommand reads as Customer: the field diogen names after the type
// the command is wired as, http.CustomerCommand.
func commandName(field string) string {
	name := strings.TrimSuffix(strings.TrimPrefix(field, "http"), "Command")
	if name == "" || !unicode.IsUpper(rune(name[0])) {
		return exported(field)
	}
	return name
}

// What Boot supplies whenever the scenario did not, so the container never
// reaches the constructors under these fields and never reads their variables.
func (s shape) filled() map[string]bool {
	out := map[string]bool{}
	for _, list := range [][]string{s.Database, s.Redis, s.Logger, s.Hilton, s.Consumer, s.Publisher} {
		for _, field := range list {
			out[field] = true
		}
	}
	for _, dead := range s.Dead {
		out[dead.Field] = true
	}
	for _, n := range s.Neighbours {
		out[n.Field] = true
	}
	return out
}

// diogen names a transport grouped by di.For "<Alias><Type>For<Consumer>": the
// consumer is what a step knows the neighbour by.
func neighbourName(field string, ref waffle.TypeRef, imports map[string]string) string {
	for alias, p := range imports {
		if p != ref.Path {
			continue
		}
		if name, ok := strings.CutPrefix(field, exported(alias)+ref.Name+"For"); ok && name != "" {
			return name
		}
	}
	return field
}

// A typed client of another service.
type outbound struct {
	Field string
	Path  string
	Name  string
	Alias string
}

// protoc-gen-go-grpc names XClient's constructor NewXClient.
func grpcClients(file *ast.File, types map[string]waffle.TypeRef) []outbound {
	var out []outbound
	for field, doc := range constructors(file) {
		ref, ok := types[field]
		if ok && strings.HasSuffix(ref.Name, "Client") && doc == ref.Path+".New"+ref.Name {
			out = append(out, outbound{Field: field, Path: ref.Path, Name: ref.Name})
		}
	}
	slices.SortFunc(out, func(a, b outbound) int { return strings.Compare(a.Field, b.Field) })
	return out
}

// What builds each Replacements field, as diogen writes it above the field.
func constructors(file *ast.File) map[string]string {
	out := map[string]string{}
	structure := structType(file, "Replacements")
	if structure == nil {
		return out
	}
	for _, field := range structure.Fields.List {
		if field.Doc == nil {
			continue
		}
		for _, name := range field.Names {
			out[name.Name] = strings.TrimSpace(field.Doc.Text())
		}
	}
	return out
}

func commands(file *ast.File, imports map[string]string) (single, lists []string) {
	structure := structType(file, "Application")
	if structure == nil {
		return nil, nil
	}
	command := func(t ast.Expr) bool {
		selector, ok := t.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != "Command" {
			return false
		}
		x, ok := selector.X.(*ast.Ident)
		return ok && imports[x.Name] == "github.com/ribora/waffle/app"
	}
	for _, field := range structure.Fields.List {
		into := &single
		if list, ok := field.Type.(*ast.ArrayType); ok && list.Len == nil && command(list.Elt) {
			into = &lists
		} else if !command(field.Type) {
			continue
		}
		for _, name := range field.Names {
			*into = append(*into, exported(name.Name))
		}
	}
	slices.Sort(single)
	slices.Sort(lists)
	return single, lists
}

// A di.Tags collection shares its element type with a single seam, and filling
// a collection with one recorder would be a different container.
func collectionFields(file *ast.File) map[string]bool {
	out := map[string]bool{}
	structure := structType(file, "Replacements")
	if structure == nil {
		return out
	}
	for _, field := range structure.Fields.List {
		if _, ok := field.Type.(*ast.ArrayType); !ok {
			continue
		}
		for _, name := range field.Names {
			out[name.Name] = true
		}
	}
	return out
}

// InitAppWith as a graph: which Replacements field guards each constructor,
// what each constructor reads from the container and from the environment.
type graph struct {
	owner  map[string]string // container field -> Replacements field
	blocks []block
	reads  []envRead
}

type block struct {
	guards []string // Replacements fields
	reads  map[string]bool
	keys   []string
	driver string // what sql.NewDb is given, when it is a literal
}

func readGraph(fset *token.FileSet, file *ast.File, body *ast.BlockStmt) graph {
	g := graph{owner: map[string]string{}}
	if body != nil {
		imports := waffle.ImportAliases(file)
		stmts, locals := waffle.BuildStatements(body), waffle.Locals(body)
		for _, stmt := range stmts {
			if field, seam, ok := waffle.PrologueAssignment(stmt); ok {
				g.owner[field] = seam
			}
		}
		for _, stmt := range stmts {
			guarded, ok := stmt.(*ast.IfStmt)
			if !ok {
				continue
			}
			guards := g.owners(waffle.GuardedFields(guarded.Cond))
			if len(guards) == 0 {
				continue
			}
			b := block{guards: guards, reads: waffle.ContainerReads(guarded.Body, locals), driver: sqlDriver(guarded.Body, imports)}
			for _, read := range envReads(fset, file, guarded.Body, nil) {
				b.keys = append(b.keys, read.Key)
			}
			g.blocks = append(g.blocks, b)
		}
	}
	g.reads = envReads(fset, file, file, g.owners)
	return g
}

func sqlDriver(body *ast.BlockStmt, imports map[string]string) string {
	var out string
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != "NewDb" {
			return true
		}
		if pkg, ok := selector.X.(*ast.Ident); !ok || imports[pkg.Name] != sqlDb.Path {
			return true
		}
		if literal, ok := call.Args[0].(*ast.BasicLit); ok && literal.Kind == token.STRING {
			out, _ = strconv.Unquote(literal.Value)
		}
		return false
	})
	return out
}

func (g graph) driver(field string) string {
	for _, b := range g.blocks {
		if b.driver != "" && slices.Contains(b.guards, field) {
			return b.driver
		}
	}
	return ""
}

func (g graph) owners(fields []string) []string {
	var out []string
	for _, field := range fields {
		if seam, ok := g.owner[field]; ok && !slices.Contains(out, seam) {
			out = append(out, seam)
		}
	}
	return out
}

// Who the connection was built for and what it reads: the panic has to say
// which replacement did not take, and nothing here knows a naming convention.
func (g graph) label(field string, types map[string]waffle.TypeRef) string {
	var own []string
	for container, seam := range g.owner {
		if seam == field {
			own = append(own, container)
		}
	}
	var consumers, keys []string
	for _, b := range g.blocks {
		if slices.Contains(b.guards, field) {
			keys = append(keys, b.keys...)
			continue
		}
		if !slices.ContainsFunc(own, func(c string) bool { return b.reads[c] }) {
			continue
		}
		for _, guard := range b.guards {
			if ref, ok := types[guard]; ok {
				consumers = append(consumers, path.Base(ref.Path)+"."+ref.Name)
			}
		}
	}
	slices.Sort(consumers)
	consumers = slices.Compact(consumers)
	slices.Sort(keys)
	keys = slices.Compact(keys)

	label := field
	if len(consumers) > 0 {
		label = strings.Join(consumers, ", ")
	}
	if len(keys) > 0 {
		label += " (" + strings.Join(keys, ", ") + ")"
	}
	return label
}

// Field name to the name of its type, off the Application struct. Arguments to
// the daemon's constructors are bare container fields, so this is what says
// which of them is the interceptor chain and which is the handler list.
func containerFields(file *ast.File) map[string]string {
	out := map[string]string{}
	structure := structType(file, "Application")
	if structure == nil {
		return out
	}
	for _, field := range structure.Fields.List {
		for _, name := range field.Names {
			out[name.Name] = typeName(field.Type)
		}
	}
	return out
}

func structType(file *ast.File, name string) *ast.StructType {
	for _, decl := range file.Decls {
		generic, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range generic.Specs {
			typed, ok := spec.(*ast.TypeSpec)
			if !ok || typed.Name.Name != name {
				continue
			}
			if structure, ok := typed.Type.(*ast.StructType); ok {
				return structure
			}
		}
	}
	return nil
}

// Read off the daemon's own construction call, so the harness serves what the
// daemon serves rather than holding a second opinion about it.
func grpcCommand(body *ast.BlockStmt, types map[string]string) wiring {
	var out wiring
	if body == nil {
		return out
	}
	ast.Inspect(body, func(n ast.Node) bool {
		block, ok := n.(*ast.BlockStmt)
		if !ok {
			return true
		}
		for i, stmt := range block.List {
			local, call, ok := definedBy(stmt, "NewGrpcCommand")
			if !ok {
				continue
			}
			for _, arg := range call.Args {
				if name, ok := waffle.QualifiedBy(arg, "container"); ok {
					out.assign(name, types[name])
				}
			}
			out.Command = exported(storedAs(block.List[i+1:], local, types, "GrpcCommand"))
			return false
		}
		return true
	})
	return out
}

// diogen stores one built value in a field per type it is wired as; an empty
// kind takes the first.
func storedAs(stmts []ast.Stmt, local string, types map[string]string, kind string) string {
	for _, stmt := range stmts {
		assign, ok := stmt.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
			continue
		}
		if value, ok := assign.Rhs[0].(*ast.Ident); !ok || value.Name != local {
			continue
		}
		if field, ok := waffle.QualifiedBy(assign.Lhs[0], "container"); ok && (kind == "" || types[field] == kind) {
			return field
		}
	}
	return ""
}

// By the field's own type, not by position: every argument here is a bare
// container field, and the constructors take more of them than these.
func (w *wiring) assign(name, kind string) {
	getter := exported(name)
	collection := strings.HasPrefix(kind, "[]")
	elem := strings.TrimPrefix(kind, "[]")
	switch {
	case getter == "" || kind == "":
	case strings.Contains(elem, "StreamInterceptor"):
		w.Stream = getter
	case strings.Contains(elem, "Interceptor"):
		w.Interceptors = getter
	case strings.Contains(elem, "ServiceHandler"):
		w.Handlers = getter
	case strings.HasSuffix(elem, "Mux"):
		w.Mux = getter
	// Only as a collection: a single Router left unassigned reaches read(),
	// which refuses it by name rather than scaffolding a broken serve.
	case strings.HasSuffix(elem, "Router") && collection:
		w.Routers = getter
	case strings.HasSuffix(elem, "Global"):
		w.Global = getter
	}
}

func exported(name string) string {
	if name == "" {
		return ""
	}
	return string(unicode.ToUpper(rune(name[0]))) + name[1:]
}

func typeName(expr ast.Expr) string {
	if array, ok := expr.(*ast.ArrayType); ok {
		return "[]" + typeName(array.Elt)
	}
	if selector, ok := expr.(*ast.SelectorExpr); ok {
		return selector.Sel.Name
	}
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Name
	}
	return ""
}
