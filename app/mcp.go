//go:build !js

// Tools for other assistants, such as the Claude app. They talk to the program
// over its standard input and output with the Model Context Protocol:
// https://modelcontextprotocol.io/specification

package app

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/digitalworkhorse-ai/opencourseauthor/ai"
	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
)

// Versions of the protocol that work the same for us, the newest first.
var mcpVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type toolArguments struct {
	Type, Title, Language, File string
	Steps                       []ai.Step
}

type tool struct {
	about  string
	reads  bool // changes nothing
	needs  []string
	fields map[string]any
	run    func(t *tools, ctx context.Context, a toolArguments) (any, error)
}

// tools work only in one folder.
type tools struct {
	s      *Server
	folder string
}

func field(about string) map[string]any {
	return map[string]any{"type": "string", "description": about}
}

var stepsField = map[string]any{"type": "array", "description": "Changes, carried out in this order. If one does not fit, nothing is changed.", "items": map[string]any{
	"type": "object", "required": []string{"op", "path"}, "properties": map[string]any{
		"op": map[string]any{"type": "string", "enum": []string{"set", "insert", "remove"}}, "path": field("For example questions/0/params/question"), "value": field("JSON as a string")}}}

var toolList map[string]tool

func init() {
	toolList = map[string]tool{
		"list_exercise_types": {about: "Lists the kinds of exercises that can be made.", reads: true, run: (*tools).types},
		"describe_exercise_type": {about: "Describes the form of a kind of exercise and how steps change it. Call this before create_exercise.", reads: true, needs: []string{"type"},
			fields: map[string]any{"type": field("A name from list_exercise_types")}, run: (*tools).describe},
		"list_exercises": {about: "Lists the exercises in the folder of OpenCourseAuthor.", reads: true, run: (*tools).list},
		"read_exercise": {about: "Returns the form and the content of an exercise.", reads: true, needs: []string{"file"},
			fields: map[string]any{"file": field("A name from list_exercises")}, run: (*tools).read},
		"create_exercise": {about: "Makes a new exercise and saves it as an H5P file. Never replaces a file.", needs: []string{"type", "title", "language", "steps"},
			fields: map[string]any{"type": field("A name from list_exercise_types"), "title": field("Title, also the name of the file"), "language": field("Two letters, for example de"), "steps": stepsField}, run: (*tools).create},
		"change_exercise": {about: "Changes an exercise in the folder and saves it. Read it first.", needs: []string{"file", "steps"},
			fields: map[string]any{"file": field("A name from list_exercises"), "steps": stepsField}, run: (*tools).change},
	}
}

// ServeTools answers until in ends. Nothing else may write to out.
func (s *Server) ServeTools(ctx context.Context, in io.Reader, out io.Writer, folder string) error {
	t := &tools{s, folder}
	lines := bufio.NewScanner(in)
	lines.Buffer(nil, maxBody)
	encoder := json.NewEncoder(out)
	for lines.Scan() {
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		answer := map[string]any{"jsonrpc": "2.0", "id": nil}
		if json.Unmarshal(lines.Bytes(), &request) != nil {
			answer["error"] = map[string]any{"code": -32700, "message": "this is not JSON"}
		} else if len(request.ID) == 0 {
			continue // a notification
		} else {
			answer["id"] = request.ID
			if result, ok := t.answer(ctx, request.Method, request.Params); ok {
				answer["result"] = result
			} else {
				answer["error"] = map[string]any{"code": -32601, "message": "unknown method or tool"}
			}
		}
		if err := encoder.Encode(answer); err != nil {
			return err
		}
	}
	return lines.Err()
}

func (t *tools) answer(ctx context.Context, method string, params json.RawMessage) (any, bool) {
	switch method {
	case "initialize":
		var hello struct{ ProtocolVersion string }
		json.Unmarshal(params, &hello)
		if !slices.Contains(mcpVersions, hello.ProtocolVersion) {
			hello.ProtocolVersion = mcpVersions[0]
		}
		return map[string]any{"protocolVersion": hello.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo":   map[string]any{"name": "opencourseauthor", "title": "OpenCourseAuthor", "version": "1"},
			"instructions": "Makes interactive exercises for learners as H5P files. List the types, describe the one that fits, then create it. Tell the user the name of the file and that it is in " + short(t.folder) + ", where OpenCourseAuthor can open it."}, true
	case "ping":
		return map[string]any{}, true
	case "tools/list":
		list := []any{}
		for _, name := range slices.Sorted(maps.Keys(toolList)) {
			one := toolList[name]
			fields := one.fields
			if fields == nil {
				fields = map[string]any{}
			}
			schema := map[string]any{"type": "object", "properties": fields}
			if len(one.needs) > 0 {
				schema["required"] = one.needs
			}
			list = append(list, map[string]any{"name": name, "description": one.about, "inputSchema": schema,
				"annotations": map[string]any{"readOnlyHint": one.reads, "destructiveHint": name == "change_exercise", "openWorldHint": false}})
		}
		return map[string]any{"tools": list}, true
	case "tools/call":
		var call struct {
			Name      string
			Arguments toolArguments
		}
		err := json.Unmarshal(params, &call)
		one, ok := toolList[call.Name]
		if !ok {
			return nil, false
		}
		var result any
		if err == nil {
			result, err = one.run(t, ctx, call.Arguments)
		}
		if err != nil {
			return map[string]any{"isError": true, "content": []any{map[string]string{"type": "text", "text": err.Error()}}}, true
		}
		text, isText := result.(string)
		if !isText {
			raw, _ := json.Marshal(result)
			text = string(raw)
		}
		return map[string]any{"content": []any{map[string]string{"type": "text", "text": text}}}, true
	}
	return nil, false
}

func (t *tools) types(context.Context, toolArguments) (any, error) {
	_, kinds := t.s.kinds(used{})
	list := []map[string]string{}
	for _, kind := range kinds {
		list = append(list, map[string]string{"type": kind.Name, "about": kind.About})
	}
	return list, nil
}

func (t *tools) library(name string) (*h5p.Library, error) {
	libraries, _ := t.s.kinds(used{})
	if lib := t.s.types[libraries[name]]; lib != nil {
		return lib, nil
	}
	return nil, fmt.Errorf("there is no type %q, see list_exercise_types", name)
}

func (t *tools) describe(_ context.Context, a toolArguments) (any, error) {
	lib, err := t.library(a.Type)
	if err != nil {
		return nil, err
	}
	return ai.Rules() + "\n\nFORM\n" + lib.Outline(t.s.types), nil
}

func (t *tools) list(context.Context, toolArguments) (any, error) {
	names := []string{}
	entries, err := os.ReadDir(t.folder)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, entry := range entries {
		if h5p.IsRegular(filepath.Join(t.folder, entry.Name()), entry.Type()) && strings.EqualFold(filepath.Ext(entry.Name()), ".h5p") {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// open finds an exercise by its name. A path would leave the folder.
func (t *tools) open(name string) (*h5p.Package, *h5p.Library, h5p.Libraries, error) {
	names, err := t.list(context.Background(), toolArguments{})
	if err != nil {
		return nil, nil, nil, err
	}
	if !slices.Contains(names.([]string), name) {
		return nil, nil, nil, fmt.Errorf("there is no exercise %q, see list_exercises", name)
	}
	pkg, err := h5p.Open(filepath.Join(t.folder, name))
	if err != nil {
		return nil, nil, nil, err
	}
	reader := &Server{types: t.s.types}
	if err := reader.use(pkg); err != nil {
		return nil, nil, nil, err
	}
	main := reader.mainLibrary()
	if main == nil {
		pkg.Close()
		return nil, nil, nil, errors.New("the content type is missing in this file")
	}
	return pkg, main, reader.libs, nil
}

func (t *tools) read(_ context.Context, a toolArguments) (any, error) {
	pkg, main, libs, err := t.open(a.File)
	if err != nil {
		return nil, err
	}
	defer pkg.Close()
	brief, err := main.Brief(pkg.Content(), libs)
	if err != nil {
		return nil, err
	}
	return ai.Rules() + "\n\nFORM\n" + main.Outline(libs) + "\n\nCONTENT\n" + string(brief), nil
}

func (t *tools) create(ctx context.Context, a toolArguments) (any, error) {
	lib, err := t.library(a.Type)
	if err != nil {
		return nil, err
	}
	if len(a.Steps) == 0 || strings.TrimSpace(a.Title) == "" {
		return nil, errors.New("title or steps are missing")
	}
	prefs := t.s.preferences()
	pkg, err := h5p.Create(a.Title, prefs.language(lib, a.Language), lib, t.s.types)
	if err != nil {
		return nil, err
	}
	defer pkg.Close()
	if err := t.s.prefer(pkg, lib, prefs); err != nil {
		return nil, err
	}
	missing, err := t.apply(ctx, pkg, lib, t.s.types, a)
	if err == nil { // also in what the steps have added
		err = switchOff(pkg, prefs.buttons(), lib, t.s.types)
	}
	if err != nil {
		return nil, err
	}
	name, err := t.s.finish(pkg, t.folder, "h5p")
	if err != nil {
		return nil, err
	}
	return saved(name, missing), nil
}

func (t *tools) change(ctx context.Context, a toolArguments) (any, error) {
	pkg, main, libs, err := t.open(a.File)
	if err != nil {
		return nil, err
	}
	defer pkg.Close()
	a.Language = pkg.Language(main, libs)
	missing, err := t.apply(ctx, pkg, main, libs, a)
	if err != nil {
		return nil, err
	}
	if err := pkg.Save(pkg.Path()); err != nil {
		return nil, err
	}
	return saved(a.File, missing), nil
}

func (t *tools) apply(ctx context.Context, pkg *h5p.Package, main *h5p.Library, libs h5p.Libraries, a toolArguments) (lack, error) {
	files := map[string]wished{}
	next, missing, err := t.s.apply(ctx, main, libs, pkg.Content(), a.Steps, a.Language, files, used{})
	if err == nil {
		err = addWishes(pkg, next, files)
	}
	if err == nil {
		err = pkg.SetContent(next)
	}
	if err == nil {
		err = pkg.AddLibraries(libs)
	}
	return missing, err
}

// saved names the file and what it lacks.
func saved(name string, missing lack) map[string]string {
	result := map[string]string{"file": name}
	if len(missing.why) > 0 {
		result["missing"] = "Saved without these pictures: " + strings.Join(missing.why, "; ")
	}
	return result
}

// The Claude app has its own Node.js. This passes everything on to the
// installed program, so that updates count for both.
const bundleScript = `const { spawn } = require('node:child_process');
const program = spawn(%s, ['-mcp'], { stdio: ['pipe', 'pipe', 'inherit'], windowsHide: true });
process.stdin.pipe(program.stdin);
program.stdout.pipe(process.stdout);
program.on('error', (error) => { console.error('OpenCourseAuthor was not found: ' + error.message); process.exit(1); });
program.on('exit', (code) => process.exit(code ?? 1));
program.stdin.on('error', () => {});
`

// writeBundle writes an extension for the Claude app:
// https://github.com/modelcontextprotocol/mcpb
func writeBundle(w io.Writer, program string) error {
	type about struct {
		Name string `json:"name"`
		Text string `json:"description"`
	}
	list := []about{}
	for _, name := range slices.Sorted(maps.Keys(toolList)) {
		list = append(list, about{name, toolList[name].about})
	}
	manifest, err := json.MarshalIndent(map[string]any{
		"manifest_version": "0.3", "name": "opencourseauthor", "display_name": "OpenCourseAuthor", "version": "1.0.0",
		"description": "Create and change interactive H5P exercises. Needs OpenCourseAuthor on this computer.",
		"author":      map[string]string{"name": "Digital Workhorse UG (haftungsbeschränkt)", "url": "https://opencourseauthor.com"},
		"homepage":    "https://opencourseauthor.com", "license": "AGPL-3.0", "tools": list,
		"server": map[string]any{"type": "node", "entry_point": "server/index.js",
			"mcp_config": map[string]any{"command": "node", "args": []string{"${__dirname}/server/index.js"}, "env": map[string]string{}}},
	}, "", "  ")
	if err != nil {
		return err
	}
	path, err := json.Marshal(program)
	if err != nil {
		return err
	}
	archive := zip.NewWriter(w)
	for name, data := range map[string]string{"manifest.json": string(manifest), "server/index.js": fmt.Sprintf(bundleScript, path)} {
		file, err := archive.Create(name)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(file, data); err != nil {
			return err
		}
	}
	return archive.Close()
}

// exportBundle saves the extension where the user wants it.
func (s *Server) exportBundle(w http.ResponseWriter, r *http.Request) {
	if s.AskPage == nil {
		fail(w, http.StatusNotImplemented, errors.New("this works only in the window"))
		return
	}
	program := os.Getenv("APPIMAGE")
	var err error
	if program == "" {
		program, err = os.Executable()
	}
	target := ""
	if err == nil {
		target, err = s.AskPage("OpenCourseAuthor.mcpb")
	}
	if err == nil && target != "" {
		if !strings.EqualFold(filepath.Ext(target), ".mcpb") {
			target = withEnding(target, ".mcpb")
		}
		err = s.saveExport(target, func(out io.Writer) error { return writeBundle(out, program) })
	}
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	reply(w, map[string]any{"saved": target != ""})
}
