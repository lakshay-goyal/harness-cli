package blocks

import (
	"path"
	"regexp"
	"strings"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
)

// The n8n node types the http.read_each, text.format and file.write writers add; they match internal/assets/n8n/node_types.json.
const (
	n8nTypeConvertToFile    = "n8n-nodes-base.convertToFile"
	n8nTypeReadWriteFile    = "n8n-nodes-base.readWriteFile"
	n8nConvertToFileVersion = 1.1
	n8nReadWriteFileVersion = 1
	n8nHTTPRequestVersion   = 4.2
	n8nCodeVersion          = 2
	n8nDefaultTimeoutMillis = 10000
	n8nFileBinaryField      = "data"
	n8nParamOptions         = "options"
	// n8nOptionResponse is the HTTP Request node's response option; n8n nests it twice ({response: {response: …}}).
	n8nOptionResponse = "response"
	// n8nText is the word "text": the default text field, the text response format and the text email type.
	n8nText                      = "text"
	n8nTextToFileNameSuffix      = " text to file"
	n8nReadEachItemsNameSuffix   = " list items"
	n8nReadEachDefaultMaxItems   = 50
	n8nReadEachSettingsMarker    = "__FORGE_READ_EACH_SETTINGS__"
	n8nSettingsMarker            = "__FORGE_TEXT_FORMAT_SETTINGS__"
	n8nNoteReadEachItems         = "n8n runs this request once per item and fills the URL from each item's field; the helper node before it keeps the first max_items items and turns plain values (such as story ids) into items; the 120 second and 10 MB limits of the whole step are not enforced in n8n"
	n8nNoteFileAccess            = "n8n 2.x writes files only inside the folders N8N_RESTRICT_FILE_ACCESS_TO allows (default ~/.n8n-files); allow the folder of this path, or the write fails"
	n8nNoteFileWritePath         = "a relative file.write path is relative to n8n's working folder, not to the product folder; use an absolute path"
	n8nNoteFileWriteMock         = "workflow.mock.json pins this node and the test copy replaces it, so a Forge test never writes the file"
	n8nNoteTextFormatCodeComment = "// Forge text.format: turn every incoming item into one line of text, with no model.\n"
)

// N8nFileWriteMockNote is the note on a file.write node, used by tests.
const N8nFileWriteMockNote = n8nNoteFileWriteMock

// n8nURLPlaceholderPattern splits a url template into the text before, the {field} and the text after it.
var n8nURLPlaceholderPattern = regexp.MustCompile(`^([^{}]*)\{([A-Za-z_][A-Za-z0-9_.]*)\}([^{}]*)$`)

// n8nTextFormatCode renders the items exactly like the Node and Python runtimes (blocks.ts runTextFormat): an incoming
// item that holds an items or list field (a list, or a text holding a JSON list) gives one line per entry; any
// other incoming item is one line.
const n8nTextFormatCode = n8nNoteTextFormatCodeComment + `const settings = ` + n8nSettingsMarker + `;
const fieldPattern = /\{([A-Za-z_][A-Za-z0-9_.]*)\}/g;
function canonical(value) {
  if (Array.isArray(value)) return "[" + value.map(canonical).join(",") + "]";
  if (value !== null && typeof value === "object") {
    return "{" + Object.keys(value).sort().map((key) => JSON.stringify(key) + ":" + canonical(value[key])).join(",") + "}";
  }
  return JSON.stringify(value);
}
function fieldOf(item, field) {
  if (item === null || typeof item !== "object" || Array.isArray(item)) return item;
  if (Object.hasOwn(item, field)) return item[field];
  let current = item;
  for (const part of field.split(".")) {
    if (current === null || typeof current !== "object" || Array.isArray(current) || !Object.hasOwn(current, part)) return undefined;
    current = current[part];
  }
  return current;
}
function plainText(value) {
  if (value === undefined || value === null) return "";
  if (typeof value === "string") return value;
  if (typeof value === "number" || typeof value === "boolean") return String(value);
  return canonical(value);
}
function listOf(value) {
  if (Array.isArray(value)) return value;
  if (typeof value !== "string") return undefined;
  try {
    const parsed = JSON.parse(value);
    return Array.isArray(parsed) ? parsed : undefined;
  } catch (error) {
    return undefined;
  }
}
const items = [];
for (const entry of $input.all()) {
  const json = entry.json;
  const isObject = json !== null && typeof json === "object" && !Array.isArray(json);
  const list = isObject ? (listOf(json.items) ?? listOf(json.list)) : undefined;
  if (list !== undefined) items.push(...list);
  else items.push(json);
}
const kept = items.slice(0, settings.max_items ?? items.length);
const lines = kept.map((item) => settings.item.replace(fieldPattern, (_match, field) => plainText(fieldOf(item, field))));
const separator = typeof settings.separator === "string" ? settings.separator : "\n";
return [{ json: { text: (settings.header ?? "") + lines.join(separator) + (settings.footer ?? "") } }];
`

// n8nReadEachItemsCode is the helper node before http.read_each. It reads the incoming list like the Node and Python
// runtimes (blocks.ts runHttpReadEach): an items list, or a text or body that holds a JSON list. It keeps the first
// max_items, turns every plain value into an item with the placeholder field and keeps object items as they are.
const n8nReadEachItemsCode = "// Forge http.read_each: one item per list entry, at most max_items, so the next node reads one URL per item.\n" + `const settings = ` + n8nReadEachSettingsMarker + `;
function listOf(value) {
  if (Array.isArray(value)) return value;
  if (typeof value !== "string") return undefined;
  try {
    const parsed = JSON.parse(value);
    return Array.isArray(parsed) ? parsed : undefined;
  } catch (error) {
    return undefined;
  }
}
const entries = [];
let sawList = false;
for (const incoming of $input.all()) {
  const json = incoming.json;
  const isObject = json !== null && typeof json === "object" && !Array.isArray(json);
  const keys = isObject ? Object.keys(json) : [];
  const list = isObject ? (listOf(json.items) ?? listOf(json.list) ?? listOf(json.body) ?? listOf(json.text) ?? listOf(json.data)) : listOf(json);
  if (list !== undefined) { sawList = true; entries.push(...list); }
  else if (isObject && keys.length === 1 && keys[0] === "data" && (json.data === null || typeof json.data !== "object")) entries.push(json.data);
  else entries.push(json);
}
if (entries.length === 0 && sawList) return [];
if (entries.length === 0) throw new Error("missing_input: http.read_each needs an items list (a list, or a text holding a JSON list)");
function wrap(value) {
  let result = value;
  for (const part of settings.field.split(".").reverse()) result = { [part]: result };
  return result;
}
function plainField(item) {
  let current = item;
  for (const part of settings.field.split(".")) {
    if (current === null || typeof current !== "object" || Array.isArray(current) || !Object.hasOwn(current, part)) return undefined;
    current = current[part];
  }
  return current;
}
return entries.slice(0, settings.max_items).map((entry) => {
  if (entry === null || typeof entry !== "object") return { json: wrap(entry) };
  const value = plainField(entry);
  if (value === undefined || value === null || typeof value === "object") {
    throw new Error("missing_input: a list item has no plain value for {" + settings.field + "}");
  }
  return { json: entry };
});
`

// buildN8nEachTextFileBlockNode maps http.read_each, text.format and file.write to their n8n nodes.
func buildN8nEachTextFileBlockNode(step BlockStep, definition definitions.BlockDefinition, settings map[string]any) (N8nNodeOutput, error) {
	switch step.Node.Block {
	case "http.read_each":
		return buildN8nHTTPReadEachNode(step, definition)
	case "text.format":
		return buildN8nTextFormatNode(step, definition)
	case "file.write":
		return buildN8nFileWriteNodes(step, definition, settings)
	}
	return N8nNodeOutput{}, builderrors.NewErrBlockNotForFramework(step.Node.Block, step.Framework, nil)
}

// buildN8nHTTPReadEachNode maps http.read_each to one HTTP Request node, which n8n runs once per incoming item.
func buildN8nHTTPReadEachNode(step BlockStep, definition definitions.BlockDefinition) (N8nNodeOutput, error) {
	urlExpression, err := n8nReadEachURLExpression(step.Node.Settings)
	if err != nil {
		return N8nNodeOutput{}, err
	}
	responseFormat := "json"
	if response, _ := step.Node.Settings[n8nOptionResponse].(string); response == n8nText {
		responseFormat = n8nText
	}
	timeoutMilliseconds := n8nDefaultTimeoutMillis
	if timeoutSeconds, ok := n8nNumberSetting(step.Node.Settings, "timeout_seconds"); ok {
		timeoutMilliseconds = int(timeoutSeconds * 1000)
	}
	options := map[string]any{
		"timeout":         timeoutMilliseconds,
		n8nOptionResponse: map[string]any{n8nOptionResponse: map[string]any{"responseFormat": responseFormat}},
	}
	params := map[string]any{"method": "GET", "url": urlExpression, n8nParamOptions: options}
	notes := []string{n8nNoteSafeReadingPrefix, n8nNoteReadEachItems}
	result := blockN8nNode(step, definition, n8nTypeHTTPRequest, n8nHTTPRequestVersion, params, nil, notes)
	itemsNode, err := n8nReadEachItemsNode(step)
	if err != nil {
		return N8nNodeOutput{}, err
	}
	result.Before = &itemsNode
	return result, nil
}

// n8nReadEachItemsNode builds the Code node that runs before the HTTP Request: it keeps the first max_items items.
func n8nReadEachItemsNode(step BlockStep) (buildmodels.N8nNode, error) {
	template, _ := step.Node.Settings["url"].(string)
	match := n8nURLPlaceholderPattern.FindStringSubmatch(template)
	if match == nil {
		return buildmodels.N8nNode{}, builderrors.NewErrBlockSettingsInvalid("http.read_each", "url", "must hold exactly one {field} placeholder")
	}
	maxItems := float64(n8nReadEachDefaultMaxItems)
	if configured, ok := n8nNumberSetting(step.Node.Settings, "max_items"); ok {
		maxItems = configured
	}
	settingsJSON, err := canonicalJSON(map[string]any{"field": match[2], "max_items": int(maxItems)})
	if err != nil {
		return buildmodels.N8nNode{}, builderrors.NewErrBlockSettingsInvalid("http.read_each", "max_items", "settings cannot be encoded: "+err.Error())
	}
	code := strings.Replace(n8nReadEachItemsCode, n8nReadEachSettingsMarker, string(settingsJSON), 1)
	params := n8nAllItemsCodeParameters(code)
	return newBlockN8nNode(step.Spec.ID, step.Node.ID+n8nReadEachItemsNameSuffix, n8nTypeCode, n8nCodeVersion, params), nil
}

// n8nReadEachURLExpression turns "https://host/item/{id}.json" into an n8n expression that URL-encodes the item's
// id field: ={{ "https://host/item/" + encodeURIComponent(String($json["id"])) + ".json" }}.
func n8nReadEachURLExpression(settings map[string]any) (string, error) {
	template, _ := settings["url"].(string)
	match := n8nURLPlaceholderPattern.FindStringSubmatch(template)
	if match == nil {
		return "", builderrors.NewErrBlockSettingsInvalid("http.read_each", "url", "must hold exactly one {field} placeholder")
	}
	itemField := "$json"
	for _, part := range strings.Split(match[2], ".") {
		itemField += "[" + n8nJSONString(part) + "]"
	}
	return "={{ " + n8nJSONString(match[1]) + " + encodeURIComponent(String(" + itemField + ")) + " + n8nJSONString(match[3]) + " }}", nil
}

// buildN8nTextFormatNode maps text.format to a Code node that renders all incoming items at once.
func buildN8nTextFormatNode(step BlockStep, definition definitions.BlockDefinition) (N8nNodeOutput, error) {
	for key, value := range step.Node.Settings {
		if text, isText := value.(string); isText && strings.Contains(text, "{{") {
			return N8nNodeOutput{}, builderrors.NewErrBlockSettingsInvalid("text.format", key, "n8n's text.format code node cannot read a {{ }} binding; write the text into the setting or the items")
		}
	}
	settingsJSON, err := canonicalJSON(step.Node.Settings)
	if err != nil {
		return N8nNodeOutput{}, builderrors.NewErrBlockSettingsInvalid("text.format", "", "settings cannot be encoded: "+err.Error())
	}
	code := strings.Replace(n8nTextFormatCode, n8nSettingsMarker, string(settingsJSON), 1)
	params := n8nAllItemsCodeParameters(code)
	return blockN8nNode(step, definition, n8nTypeCode, n8nCodeVersion, params, nil, nil), nil
}

// buildN8nFileWriteNodes maps file.write to two n8n nodes: "Convert to File" turns the text field of the incoming
// item into a binary file, then "Read/Write Files from Disk" (the main node, which the mock workflow pins) writes it.
func buildN8nFileWriteNodes(step BlockStep, definition definitions.BlockDefinition, settings map[string]any) (N8nNodeOutput, error) {
	textField, err := n8nFileWriteTextField(step)
	if err != nil {
		return N8nNodeOutput{}, err
	}
	if reason := definitions.FileWritePathProblem(n8nSettingText(settings, "path")); reason != "" {
		return N8nNodeOutput{}, builderrors.NewErrBlockSettingsInvalid("file.write", "path", reason)
	}
	mode, _ := settings["mode"].(string)
	writeParams := map[string]any{
		n8nParamOperation: "write", "fileName": n8nSettingText(settings, "path"), "dataPropertyName": n8nFileBinaryField,
		n8nParamOptions: map[string]any{"append": mode == "append"},
	}
	result := blockN8nNode(step, definition, n8nTypeReadWriteFile, n8nReadWriteFileVersion, writeParams, nil, []string{n8nNoteFileAccess, n8nNoteFileWritePath, n8nNoteFileWriteMock})
	convertParams := map[string]any{
		n8nParamOperation: "toText", "sourceProperty": textField, "binaryPropertyName": n8nFileBinaryField,
		n8nParamOptions: map[string]any{"fileName": n8nFileName(settings)},
	}
	convertNode := newBlockN8nNode(step.Spec.ID, step.Node.ID+n8nTextToFileNameSuffix, n8nTypeConvertToFile, n8nConvertToFileVersion, convertParams)
	result.Before = &convertNode
	return result, nil
}

// n8nFileWriteTextField is the item field that holds the text: the field of the in.text binding, else "text".
func n8nFileWriteTextField(step BlockStep) (string, error) {
	binding, hasBinding := step.Node.In["text"]
	if !hasBinding {
		return n8nText, nil
	}
	match := definitions.BindingPattern.FindStringSubmatch(strings.TrimSpace(binding))
	if len(match) < 3 || match[2] == "" {
		return "", builderrors.NewErrBlockSettingsInvalid("file.write", "in.text", "n8n needs in.text to name one field, such as format.out.text")
	}
	return match[2], nil
}

// n8nFileName is the file name of the binary file: the last part of a literal path, else "forge-file.txt".
func n8nFileName(settings map[string]any) string {
	filePath := n8nSettingText(settings, "path")
	name := path.Base(strings.ReplaceAll(filePath, "\\", "/"))
	if strings.HasPrefix(filePath, "=") || name == "." || name == "/" || name == "" {
		return "forge-file.txt"
	}
	return name
}

// n8nAllItemsCodeParameters are the parameters of a Code node that runs its code once for all incoming items.
func n8nAllItemsCodeParameters(code string) map[string]any {
	return map[string]any{"mode": "runOnceForAllItems", "jsCode": code}
}
