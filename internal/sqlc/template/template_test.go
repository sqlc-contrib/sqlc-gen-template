package template_test

import (
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/sqlc-dev/plugin-sdk-go/plugin"

	"github.com/sqlc-contrib/sqlc-gen-template/internal/sqlc/template"
)

// write builds a templates tree under dir from a path→body map.
func write(dir string, files map[string]string) {
	for rel, body := range files {
		full := filepath.Join(dir, rel)
		Expect(os.MkdirAll(filepath.Dir(full), 0o755)).To(Succeed())
		Expect(os.WriteFile(full, []byte(body), 0o644)).To(Succeed())
	}
}

// sampleRequest returns a minimal GenerateRequest exercising a catalog
// with one table and one query.
func sampleRequest() *plugin.GenerateRequest {
	return &plugin.GenerateRequest{
		SqlcVersion: "v1.30.0",
		Settings:    &plugin.Settings{Engine: "postgresql"},
		Catalog: &plugin.Catalog{
			Schemas: []*plugin.Schema{{
				Name: "public",
				Tables: []*plugin.Table{{
					Rel: &plugin.Identifier{Schema: "public", Name: "users"},
					Columns: []*plugin.Column{
						{Name: "id", Type: &plugin.Identifier{Name: "int4"}, NotNull: true},
						{Name: "email", Type: &plugin.Identifier{Name: "text"}, NotNull: true},
					},
				}},
			}},
		},
		Queries: []*plugin.Query{
			{Name: "GetUser", Cmd: ":one"},
		},
	}
}

var _ = Describe("Render", func() {
	var dir string

	BeforeEach(func() {
		var err error
		dir, err = os.MkdirTemp("", "sqlc-gen-template-*")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { _ = os.RemoveAll(dir) })
	})

	When("the templates directory is missing", func() {
		It("returns a stat error", func() {
			_, err := template.Render(template.Context{TemplateDir: filepath.Join(dir, "missing")})
			Expect(err).To(HaveOccurred())
		})
	})

	When("the templates directory has no .tmpl files", func() {
		It("returns a no-templates error", func() {
			_, err := template.Render(template.Context{TemplateDir: dir})
			Expect(err).To(MatchError(ContainSubstring("no .tmpl files")))
		})
	})

	When("rendering a single template", func() {
		It("emits one file with the filename stripped of .tmpl", func() {
			write(dir, map[string]string{
				"models.go.tmpl": `package {{ .Options.package_name }}
// {{ len .Request.Catalog.Schemas }} schemas
`,
			})
			files, err := template.Render(template.Context{
				Request:     sampleRequest(),
				Options:     map[string]any{"package_name": "db"},
				TemplateDir: dir,
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(files).To(HaveLen(1))
			Expect(files[0].Name).To(Equal("models.go"))
			Expect(string(files[0].Contents)).To(ContainSubstring("package db"))
			Expect(string(files[0].Contents)).To(ContainSubstring("1 schemas"))
		})
	})

	When("rendering multiple templates in nested dirs", func() {
		It("preserves directory structure", func() {
			write(dir, map[string]string{
				"models.go.tmpl":           `package x`,
				"queries/one.sql.tmpl":     `SELECT 1;`,
				"queries/sub/two.sql.tmpl": `SELECT 2;`,
			})
			files, err := template.Render(template.Context{
				Request:     sampleRequest(),
				TemplateDir: dir,
			})
			Expect(err).NotTo(HaveOccurred())
			names := make([]string, 0, len(files))
			for _, f := range files {
				names = append(names, f.Name)
			}
			Expect(names).To(ConsistOf("models.go", "queries/one.sql", "queries/sub/two.sql"))
		})
	})

	When("a template filename contains template expressions", func() {
		It("renders the filename against the context", func() {
			write(dir, map[string]string{
				"{{ .Options.name }}_models.go.tmpl": `package x`,
			})
			files, err := template.Render(template.Context{
				Request:     sampleRequest(),
				Options:     map[string]any{"name": "user"},
				TemplateDir: dir,
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(files).To(HaveLen(1))
			Expect(files[0].Name).To(Equal("user_models.go"))
		})
	})

	When("a template file starts with underscore", func() {
		It("is parsed as a partial but not emitted", func() {
			write(dir, map[string]string{
				"_header.tmpl":   `// HEADER`,
				"models.go.tmpl": `{{ template "_header.tmpl" . }}` + "\npackage x",
			})
			files, err := template.Render(template.Context{
				Request:     sampleRequest(),
				TemplateDir: dir,
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(files).To(HaveLen(1))
			Expect(files[0].Name).To(Equal("models.go"))
			Expect(string(files[0].Contents)).To(ContainSubstring("// HEADER"))
			Expect(string(files[0].Contents)).To(ContainSubstring("package x"))
		})
	})

	When("a template references a missing function", func() {
		It("returns a parse error", func() {
			write(dir, map[string]string{
				"bad.tmpl": `{{ nosuch . }}`,
			})
			_, err := template.Render(template.Context{
				Request:     sampleRequest(),
				TemplateDir: dir,
			})
			Expect(err).To(MatchError(ContainSubstring("parse")))
		})
	})

	When("the body uses language helpers", func() {
		It("resolves a column through goType", func() {
			write(dir, map[string]string{
				"out.txt.tmpl": `{{ range .Request.Catalog.Schemas }}{{ range .Tables }}{{ range .Columns }}{{ .Name }}={{ goType . }};{{ end }}{{ end }}{{ end }}`,
			})
			files, err := template.Render(template.Context{
				Request:     sampleRequest(),
				TemplateDir: dir,
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(string(files[0].Contents)).To(Equal("id=int32;email=string;"))
		})
	})

	When("a template tries to use non-hermetic sprig env function", func() {
		It("fails to parse because FuncMap uses HermeticTxtFuncMap", func() {
			write(dir, map[string]string{
				"leak.txt.tmpl": `{{ env "PATH" }}`,
			})
			_, err := template.Render(template.Context{
				Request:     sampleRequest(),
				TemplateDir: dir,
			})
			Expect(err).To(MatchError(ContainSubstring("parse")))
		})
	})

	When("rendered filenames are unsafe or duplicated", func() {
		It("rejects empty rendered filename", func() {
			write(dir, map[string]string{
				"{{ .Options.empty }}.tmpl": `x`,
			})
			_, err := template.Render(template.Context{
				Request:     sampleRequest(),
				Options:     map[string]any{"empty": "   "},
				TemplateDir: dir,
			})
			Expect(err).To(MatchError(ContainSubstring("rendered filename is empty")))
		})

		It("rejects absolute rendered filename", func() {
			write(dir, map[string]string{
				"{{ .Options.p }}.tmpl": `x`,
			})
			_, err := template.Render(template.Context{
				Request:     sampleRequest(),
				Options:     map[string]any{"p": "/etc/passwd"},
				TemplateDir: dir,
			})
			Expect(err).To(MatchError(ContainSubstring("must be relative")))
		})

		It("rejects path traversal in rendered filename", func() {
			write(dir, map[string]string{
				"{{ .Options.p }}.tmpl": `x`,
			})
			_, err := template.Render(template.Context{
				Request:     sampleRequest(),
				Options:     map[string]any{"p": "../escape.go"},
				TemplateDir: dir,
			})
			Expect(err).To(MatchError(ContainSubstring("escapes output directory")))
		})

		It("rejects duplicate rendered filenames", func() {
			write(dir, map[string]string{
				"{{ .Options.a }}.tmpl": `a`,
				"{{ .Options.b }}.tmpl": `b`,
			})
			_, err := template.Render(template.Context{
				Request:     sampleRequest(),
				Options:     map[string]any{"a": "same.go", "b": "same.go"},
				TemplateDir: dir,
			})
			Expect(err).To(MatchError(ContainSubstring("duplicate output filename")))
		})
	})

	When("naming and type helpers handle UTF-8, unsigned int2, nullable any/jsonb, and nil elements", func() {
		It("handles UTF-8 casing, unsigned int2, nullable any/jsonb, and nil proto elements safely", func() {
			fm := template.FuncMap()
			Expect(fm["upperFirst"].(func(string) string)("über")).To(Equal("Über"))
			Expect(fm["lowerFirst"].(func(string) string)("Über")).To(Equal("über"))
			Expect(fm["pascalCase"].(func(string) string)("über_файл")).To(Equal("ÜberФайл"))
			Expect(fm["camelCase"].(func(string) string)("über_файл")).To(Equal("überФайл"))

			u16Col := &plugin.Column{Name: "port", Type: &plugin.Identifier{Name: "int2"}, Unsigned: true, NotNull: true}
			Expect(fm["goType"].(func(*plugin.Column) string)(u16Col)).To(Equal("uint16"))
			Expect(fm["rustType"].(func(*plugin.Column) string)(u16Col)).To(Equal("u16"))
			Expect(fm["cppType"].(func(*plugin.Column) string)(u16Col)).To(Equal("uint16_t"))

			nullJSON := &plugin.Column{Name: "meta", Type: &plugin.Identifier{Name: "jsonb"}, NotNull: false}
			Expect(fm["goType"].(func(*plugin.Column) string)(nullJSON)).To(Equal("json.RawMessage"))
			nullUnknown := &plugin.Column{Name: "x", Type: &plugin.Identifier{Name: "custom"}, NotNull: false}
			Expect(fm["goType"].(func(*plugin.Column) string)(nullUnknown)).To(Equal("any"))

			reqWithNils := &plugin.GenerateRequest{
				Catalog: &plugin.Catalog{
					Schemas: []*plugin.Schema{nil, {Name: "public", Tables: []*plugin.Table{nil}, Enums: []*plugin.Enum{nil}}},
				},
			}
			Expect(fm["findTable"].(func(*plugin.GenerateRequest, string, string) *plugin.Table)(reqWithNils, "public", "users")).To(BeNil())
			Expect(fm["findEnum"].(func(*plugin.GenerateRequest, string, string) *plugin.Enum)(reqWithNils, "public", "status")).To(BeNil())
			Expect(fm["queriesByCmd"].(func(string, []*plugin.Query) []*plugin.Query)(":one", []*plugin.Query{nil})).To(BeEmpty())
			Expect(fm["hasColumn"].(func(*plugin.Table, string) bool)(&plugin.Table{Columns: []*plugin.Column{nil}}, "id")).To(BeFalse())
		})
	})
})
