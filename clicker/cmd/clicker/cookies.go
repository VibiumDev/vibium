package main

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newCookiesCmd() *cobra.Command {
	cookiesCmd := &cobra.Command{
		Use:   "cookies [name] [value]",
		Short: "Manage browser cookies",
		Example: `  vibium cookies
  # List all cookies

  vibium cookies "session" "abc123"
  # Set a cookie with name and value`,
		// Setting needs both a name and a value; a lone name used to be
		// swallowed and listed every cookie with exit 0.
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				return fmt.Errorf("setting a cookie needs a name and a value; pass no arguments to list cookies")
			}
			return cobra.RangeArgs(0, 2)(cmd, args)
		},
		Run: func(cmd *cobra.Command, args []string) {
			if len(args) == 2 {
				// Set cookie
				result, err := daemonCall("browser_set_cookie", map[string]interface{}{
					"name":  args[0],
					"value": args[1],
				})
				if err != nil {
					printError(err)
					return
				}
				printResult(result)
				return
			}

			// Get cookies
			result, err := daemonCall("browser_get_cookies", map[string]interface{}{})
			if err != nil {
				printError(err)
				return
			}
			printResult(result)
		},
	}

	clearCmd := &cobra.Command{
		Use:   "clear",
		Short: "Clear all cookies",
		Example: `  vibium cookies clear
  # Delete all cookies`,
		Args: cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			result, err := daemonCall("browser_delete_cookies", map[string]interface{}{})
			if err != nil {
				printError(err)
				return
			}
			printResult(result)
		},
	}

	cookiesCmd.AddCommand(clearCmd)
	return cookiesCmd
}
