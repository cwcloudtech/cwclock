package agent

import (
	"bufio"
	"cwclock/config"
	"cwclock/utils"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

var (
	promptText  string
	serverURL   string
	modelName   string
	provider    string
	interactive bool
)

var AgentCmd = &cobra.Command{
	Use:   "agent",
	Short: "Send a prompt to an AI agent backed by MCP server tools",
	Long:  "Send a prompt to an AI agent that uses MCP server tools to execute the request",
	RunE: func(cmd *cobra.Command, args []string) error {
		if !interactive && utils.IsBlank(promptText) {
			return fmt.Errorf("prompt is required (use -p or --prompt)")
		}

		agent := NewLLMAgent(serverURL, modelName, provider)
		fmt.Printf("Using model: %s (provider: %s)\n", agent.modelName, agent.provider)
		if interactive {
			return runInteractiveMode(agent, promptText)
		}

		result, err := agent.ProcessPrompt(promptText)
		if err != nil {
			err = fmt.Errorf("failed to process prompt: %w", err)
			var failure *ProviderError
			if errors.As(err, &failure) {
				// The error first, then the troubleshooting details (stderr).
				cmd.SilenceErrors, cmd.SilenceUsage = true, true
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				fmt.Fprint(os.Stderr, FormatProviderError(failure))
			}
			return err
		}

		fmt.Println(result)
		return nil
	},
}

func init() {
	AgentCmd.Flags().StringVarP(&promptText, "prompt", "p", utils.EMPTY, "The prompt to send to the LLM")
	AgentCmd.Flags().StringVarP(&serverURL, "server", "s", "http://127.0.0.1:8080/mcp", "The MCP server URL")
	AgentCmd.Flags().StringVarP(&modelName, "model", "m", config.GetDefaultAiModel(), "The LLM model to use (default: llama for openrouter, gpt-4o-mini for openai, gemini-2.5-flash for google, deepseek-chat for deepseek, claude-haiku-4-5 for anthropic)")
	AgentCmd.Flags().StringVar(&provider, "provider", config.GetDefaultAiProvider(), "LLM provider: openrouter, openai, google, deepseek, anthropic, mistral, cwcloud, litellm or litellm-oidc-pkjwt")
	AgentCmd.Flags().BoolVarP(&interactive, "interactive", "i", false, "Interactive mode (optional)")
}

func runInteractiveMode(agent *LLMAgent, initialPrompt string) error {
	fmt.Println("Interactive mode enabled. Type your prompt and press Enter.")
	fmt.Println("Type 'exit' or 'quit' to leave.")

	scanner := bufio.NewScanner(os.Stdin)

	processPrompt := func(prompt string) {
		result, err := agent.ProcessPrompt(prompt)
		if err != nil {
			fmt.Printf("Error: %v\n", err)
			var failure *ProviderError
			if errors.As(err, &failure) {
				fmt.Fprint(os.Stderr, FormatProviderError(failure))
			}
			return
		}
		fmt.Println(result)
	}

	if utils.IsNotBlank(initialPrompt) {
		processPrompt(initialPrompt)
	}

	for {
		fmt.Print("> ")
		if !scanner.Scan() {
			if err := scanner.Err(); err != nil {
				return err
			}
			fmt.Println()
			return nil
		}

		input := strings.TrimSpace(scanner.Text())
		if utils.IsBlank(input) {
			continue
		}

		if utils.ContainsValue(strings.ToLower(input), []string{"exit", "quit"}) {
			return nil
		}

		processPrompt(input)
	}
}
