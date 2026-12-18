package coreapi

// The input schemas of the core's tools, as the MCP server shows them to agents.

type field struct {
	name, typ string
	required  bool
}

func schema(fields ...field) map[string]any {
	props := map[string]any{}
	var required []string
	for _, f := range fields {
		props[f.name] = map[string]any{"type": f.typ}
		if f.required {
			required = append(required, f.name)
		}
	}
	out := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

var stackSchema = schema(field{"stack", "string", false})

var checksSchema = schema(field{"stack", "string", false}, field{"all", "boolean", false}, field{"waitSeconds", "number", false})
var checksFixSchema = schema(field{"stack", "string", false}, field{"check", "string", true}, field{"job", "string", true}, field{"fix", "string", false}, field{"waitSeconds", "number", false})

var overlaySchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"id":   map[string]any{"type": "string"},
		"name": map[string]any{"type": "string"},
		"repos": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"repo":   map[string]any{"type": "string"},
					"branch": map[string]any{"type": "string"},
					"pre":    map[string]any{"type": "array", "items": stepSchema},
					"post":   map[string]any{"type": "array", "items": stepSchema},
				},
				"required": []string{"repo", "branch"},
			},
		},
		"env":    map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
		"update": map[string]any{"type": "boolean", "description": "Set when changing an existing overlay the user asked you to change."},
	},
	"required": []string{"id", "repos"},
}

// temporaryOverlaySchema is overlaySchema without the ID and update, which a
// temporary overlay does not need: name is optional and defaults to its branch.
var temporaryOverlaySchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"name":  map[string]any{"type": "string", "description": "Optional. Defaults to temp- and the first branch."},
		"repos": overlaySchema["properties"].(map[string]any)["repos"],
		"env":   overlaySchema["properties"].(map[string]any)["env"],
	},
	"required": []string{"repos"},
}

var stepSchema = map[string]any{
	"type":       "object",
	"properties": map[string]any{"name": map[string]any{"type": "string"}, "run": map[string]any{"type": "string"}},
	"required":   []string{"run"},
}

func tagSchema(write bool) map[string]any {
	fields := []field{{"kind", "string", true}, {"stack", "string", false}}
	if write {
		fields = append(fields, field{"id", "string", true}, field{"tags", "array", true})
	}
	out := schema(fields...)
	properties := out["properties"].(map[string]any)
	properties["kind"] = map[string]any{"type": "string", "enum": []string{"repos", "overlays", "checks"}}
	if write {
		properties["tags"] = stringArraySchema
	}
	return out
}

var StackConfigSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"stack":        map[string]any{"type": "string", "description": "Stack ID. Defaults to the active stack for updates and is derived from the name for creation."},
		"create":       map[string]any{"type": "boolean"},
		"name":         map[string]any{"type": "string"},
		"projectName":  map[string]any{"type": "string"},
		"composeHook":  map[string]any{"type": "string", "description": "Local command that supplies Compose inputs. Use an empty string to clear it."},
		"composeFiles": stringArraySchema,
		"profiles":     stringArraySchema,
		"serviceRepos": map[string]any{"type": "object", "additionalProperties": stringArraySchema},
		"serviceTags":  map[string]any{"type": "object", "additionalProperties": stringArraySchema, "description": "Tags by service. Use slash-separated paths for sub-tags, such as Platform/Database. Pass an empty object to clear all tags."},
		"checks":       map[string]any{"type": "array", "items": checkConfigSchema()},
	},
	"additionalProperties": false,
}

func checkConfigSchema() map[string]any {
	check := schema(
		field{"id", "string", true}, field{"name", "string", true}, field{"run", "string", true},
		field{"warning", "boolean", false}, field{"hint", "string", false},
	)
	check["properties"].(map[string]any)["fixes"] = map[string]any{
		"type":  "array",
		"items": schema(field{"id", "string", true}, field{"label", "string", true}, field{"run", "string", true}),
	}
	return check
}

var stringArraySchema = map[string]any{"type": "array", "items": map[string]any{"type": "string"}}

var branchSetSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"branch": map[string]any{"type": "string"},
		"repos":  stringArraySchema,
		"base":   map[string]any{"type": "string", "description": "Optional. The commit to start from in every repo. Defaults to each repo's default branch."},
	},
	"required": []string{"branch", "repos"},
}

var syncSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"id":       map[string]any{"type": "string"},
		"strategy": map[string]any{"type": "string", "enum": []string{"rebase", "merge"}},
	},
	"required": []string{"id"},
}

var deleteBranchesSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"branches": map[string]any{
			"type":  "array",
			"items": schema(field{"repo", "string", true}, field{"branch", "string", true}, field{"expectedTip", "string", false}, field{"discardUnpushed", "boolean", false}),
		},
	},
	"required": []string{"branches"},
}

var dropStashesSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"stashes": map[string]any{"type": "array", "items": schema(field{"repo", "string", true}, field{"hash", "string", true})},
	},
	"required": []string{"stashes"},
}

var pruneWorktreesSchema = map[string]any{
	"type":       "object",
	"properties": map[string]any{"repos": stringArraySchema},
	"required":   []string{"repos"},
}
