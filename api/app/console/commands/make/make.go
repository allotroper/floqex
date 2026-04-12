package make

import (
	"embed"
	"fmt"
	"strings"

	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/console"
	"github.com/allotroper/floqex/api/library/storage"
	"github.com/allotroper/floqex/api/library/str"
	"github.com/iancoleman/strcase"
	"github.com/spf13/cobra"
)

type Variables struct {
	AppName            string
	TableName          string
	StructName         string
	StructNamePlural   string
	VariableName       string
	VariableNamePlural string
	PackageName        string
}

//go:embed stubs
var stubsFS embed.FS

var Make = &cobra.Command{
	Use:   "make",
	Short: "Generate file and code",
}

func init() {
	Make.AddCommand(
		Command,
		Model,
		Controller,
		Request,
		Middleware,
		Migration,
		Factory,
		Seeder,
		Policy,
		Schedule,
		Job,
	)
}

func makeModelFromString(name string) Variables {
	variables := Variables{}
	variables.AppName = "github.com/allotroper/" + config.Get("app.name") + "/api"
	variables.StructName = str.Singular(strcase.ToCamel(name))
	variables.StructNamePlural = str.Plural(variables.StructName)
	variables.TableName = str.Snake(variables.StructNamePlural)
	variables.VariableName = str.LowerCamel(variables.StructName)
	variables.PackageName = str.Snake(variables.StructName)
	variables.VariableNamePlural = str.LowerCamel(variables.StructNamePlural)
	return variables
}

func createFileFromStub(filePath string, stubName string, variables Variables, parameters ...interface{}) {

	replaces := make(map[string]string)
	if len(parameters) > 0 {
		replaces = parameters[0].(map[string]string)
	}

	if storage.Disk("local").Exists(filePath) {
		console.Exit(filePath + " already exists!")
	}

	modelData, err := stubsFS.ReadFile("stubs/" + stubName + ".stub")
	if err != nil {
		console.Exit(err.Error())
	}
	modelStub := string(modelData)

	replaces["{{AppName}}"] = variables.AppName
	replaces["{{VariableName}}"] = variables.VariableName
	replaces["{{VariableNamePlural}}"] = variables.VariableNamePlural
	replaces["{{StructName}}"] = variables.StructName
	replaces["{{StructNamePlural}}"] = variables.StructNamePlural
	replaces["{{PackageName}}"] = variables.PackageName
	replaces["{{TableName}}"] = variables.TableName
	replaces["{{ParentFolderName}}"] = str.ParentFolderName(filePath)

	for search, replace := range replaces {
		modelStub = strings.ReplaceAll(modelStub, search, replace)
	}

	err = storage.Disk("local").Put([]byte(modelStub), filePath)
	if err != nil {
		console.Exit(err.Error())
	}

	console.Success(fmt.Sprintf("[%s] created.", filePath))
}
