package commands

import (
	"fmt"

	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/site"
	"github.com/mgutz/ansi"
	"github.com/spf13/cobra"
)

var Admin = &cobra.Command{Use: "admin", Short: "Manage the site administrator"}

func init() {
	Admin.AddCommand(&cobra.Command{
		Use: "reset-password", Short: "Reset admin password and revoke all admin sessions", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			username, password, err := site.ResetPassword(database.DB)
			if err != nil {
				return err
			}
			cmd.Printf("账号：%s\n临时密码：%s\n登录后必须修改密码。\n", username, password)
			return nil
		},
	})
}

// Use stderr directly, never the application logger or server.log.
func bootstrapAdmin(cmd *cobra.Command) error {
	password, err := site.EnsureAdmin(database.DB)
	if err != nil {
		return err
	}
	if password != "" {
		separator := ansi.Color("==================================================", "yellow+bh")
		fmt.Fprintf(cmd.ErrOrStderr(), `
%s
%s

%s %s
%s %s

首次登录请修改密码。忘记密码时执行以下命令。
  docker exec -it floqex-api /floqex/api/server admin reset-password
%s
`, separator, ansi.Color("Floqex 管理后台 · 首次登录", "yellow+bh"),
			ansi.Color("账号：", "cyan+bh"), site.DefaultAdminUsername,
			ansi.Color("初始密码：", "green+bh"), password, separator)
	}
	return nil
}
