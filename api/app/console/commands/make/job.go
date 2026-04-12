package make

import (
	"fmt"
	"github.com/spf13/cobra"
	"os"
	"path/filepath"
)

var Job = &cobra.Command{
	Use:   "job",
	Short: "Create job file, example: make job listener",
	Run:   runMakeJob,
	Args:  cobra.ExactArgs(1),
}

func runMakeJob(cmd *cobra.Command, args []string) {

	model := makeModelFromString(args[0])

	dir := fmt.Sprintf("app/http/jobs/%s/", model.PackageName)
	os.MkdirAll(dir, os.ModePerm) // 0777

	filePath := filepath.Join(dir, model.PackageName+"_job.go")

	createFileFromStub(filePath, "job/job", model)
}
