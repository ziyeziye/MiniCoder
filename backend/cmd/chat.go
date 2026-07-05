package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"mini-coder/agent"
	appconfig "mini-coder/config"

	"github.com/chzyer/readline"
	"github.com/cloudwego/eino/schema"
	"github.com/spf13/cobra"
)

const version = "0.1.0"

var errExitREPL = errors.New("exit repl")

func chatCmd() *cobra.Command {
	var resumeID string
	var prompt string
	var modelOverride string
	c := &cobra.Command{
		Use:   "chat",
		Short: "Start MiniCoder CLI agent",
		Long:  "Start an interactive MiniCoder REPL backed by Eino and workspace tools.",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runChat(cmd.Context(), resumeID, prompt, modelOverride)
		},
	}
	c.Flags().StringVarP(&resumeID, "resume", "r", "", "resume a saved session")
	c.Flags().StringVarP(&prompt, "prompt", "p", "", "run one prompt and exit")
	c.Flags().StringVarP(&modelOverride, "model", "m", "", "override model for this chat process")
	c.Version = version
	return c
}

func runChat(ctx context.Context, resumeID, prompt, modelOverride string) error {
	workspace, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get workspace: %w", err)
	}
	cfg := agent.ConfigFromAppConfig(workspace, appconfig.Get())
	if strings.TrimSpace(modelOverride) != "" {
		cfg.Model = strings.TrimSpace(modelOverride)
	}
	if err := cfg.Validate(); err != nil {
		fmt.Println("MiniCoder cannot start.")
		fmt.Printf("%v\n", err)
		fmt.Println()
		fmt.Println("Example:")
		fmt.Println("  export OPENAI_API_KEY=<your-api-key>")
		fmt.Println("  export OPENAI_MODEL=gpt-4.1-mini")
		return nil
	}

	assistant, err := agent.NewDefault(ctx, cfg)
	if err != nil {
		return fmt.Errorf("create agent: %w", err)
	}
	if resumeID != "" {
		messages, model, ok := agent.LoadSession(resumeID)
		if !ok {
			return fmt.Errorf("session %q not found or unreadable", resumeID)
		}
		assistant.SetMessages(messages)
		if model != "" && model != cfg.Model {
			cfg.Model = model
			assistant, err = recreateAgent(ctx, cfg, messages)
			if err != nil {
				return fmt.Errorf("resume model %q: %w", model, err)
			}
		}
		fmt.Printf("Resumed session: %s (model: %s)\n", resumeID, cfg.Model)
	}
	if strings.TrimSpace(prompt) != "" {
		return runOnce(ctx, assistant, prompt)
	}

	fmt.Println("MiniCoder")
	fmt.Printf("Model: %s\n", cfg.Model)
	if cfg.BaseURL != "" {
		fmt.Printf("Base URL: %s\n", cfg.BaseURL)
	}
	fmt.Printf("Workspace: %s\n", cfg.Workspace)
	fmt.Println("Type /help for commands, /exit to quit.")
	fmt.Println()

	return runREPL(ctx, assistant, cfg)
}

func runREPL(ctx context.Context, assistant *agent.Agent, cfg agent.Config) error {
	if isTerminal() {
		return runReadlineREPL(ctx, assistant, cfg)
	}
	return runScannerREPL(ctx, assistant, cfg)
}

func runScannerREPL(ctx context.Context, assistant *agent.Agent, cfg agent.Config) error {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for {
		fmt.Print("You > ")
		if !scanner.Scan() {
			fmt.Println()
			return scanner.Err()
		}
		input := strings.TrimSpace(scanner.Text())
		if err := handleInput(ctx, input, &assistant, &cfg); err != nil {
			if errors.Is(err, errExitREPL) {
				return nil
			}
			return err
		}
	}
}

func runReadlineREPL(ctx context.Context, assistant *agent.Agent, cfg agent.Config) error {
	rl, err := readline.NewEx(&readline.Config{
		Prompt:      "You > ",
		HistoryFile: historyPath(),
	})
	if err != nil {
		return err
	}
	defer rl.Close()

	for {
		line, err := rl.Readline()
		if err == readline.ErrInterrupt {
			fmt.Println("Interrupted.")
			continue
		}
		if err != nil {
			fmt.Println()
			return nil
		}
		input := line
		for strings.HasSuffix(input, `\`) {
			input = strings.TrimSuffix(input, `\`) + "\n"
			rl.SetPrompt("...  ")
			next, err := rl.Readline()
			rl.SetPrompt("You > ")
			if err != nil {
				break
			}
			input += next
		}
		if err := handleInput(ctx, strings.TrimSpace(input), &assistant, &cfg); err != nil {
			if errors.Is(err, errExitREPL) {
				return nil
			}
			return err
		}
	}
}

func handleInput(ctx context.Context, input string, assistant **agent.Agent, cfg *agent.Config) error {
	if input == "" {
		return nil
	}
	if handleBuiltin(ctx, input, assistant, cfg) {
		if shouldExit(input) {
			return errExitREPL
		}
		return nil
	}
	if strings.HasPrefix(input, "/") {
		if strings.HasPrefix(input, "/model ") {
			model := strings.TrimSpace(strings.TrimPrefix(input, "/model "))
			if model == "" {
				fmt.Printf("Current model: %s\n", cfg.Model)
				return nil
			}
			next := *cfg
			next.Model = model
			recreated, recreateErr := agent.NewDefault(ctx, next)
			if recreateErr != nil {
				fmt.Printf("Error switching model: %v\n", recreateErr)
				return nil
			}
			*cfg = next
			*assistant = recreated
			fmt.Printf("Switched to %s. Conversation reset.\n", cfg.Model)
			return nil
		}
		fmt.Printf("Unknown command: %s (try /help)\n", strings.Fields(input)[0])
		return nil
	}

	return runTurn(ctx, *assistant, input)
}

func runOnce(ctx context.Context, assistant *agent.Agent, prompt string) error {
	return runTurn(ctx, assistant, prompt)
}

func runTurn(ctx context.Context, assistant *agent.Agent, input string) error {
	turnCtx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	streamed := false
	reply, err := assistant.Chat(turnCtx, input, agent.Options{
		OnToken: func(token string) {
			streamed = true
			fmt.Print(token)
		},
		OnTool: func(name, arguments string) {
			fmt.Printf("> %s(%s)\n", name, compactArgs(arguments))
		},
	})
	if err != nil {
		if turnCtx.Err() != nil {
			fmt.Println("\nInterrupted.")
			return nil
		}
		fmt.Printf("Error: %v\n", err)
		return nil
	}
	if streamed {
		fmt.Println()
	} else if reply != "" {
		fmt.Println(reply)
	}
	fmt.Println()
	return nil
}

func handleBuiltin(ctx context.Context, input string, assistant **agent.Agent, cfg *agent.Config) bool {
	switch {
	case input == "/help":
		printChatHelp()
		return true
	case input == "/reset":
		(*assistant).Reset()
		fmt.Println("Conversation reset.")
		return true
	case input == "/model":
		fmt.Printf("Current model: %s\n", cfg.Model)
		return true
	case input == "/tokens":
		prompt, completion, ok := (*assistant).TokenUsage()
		if !ok {
			fmt.Println("Tokens: unknown (provider did not return usage)")
			return true
		}
		line := fmt.Sprintf("Tokens: %d prompt + %d completion = %d total", prompt, completion, prompt+completion)
		if cost, ok := agent.EstimateCostUSD(cfg.Model, prompt, completion); ok {
			line += fmt.Sprintf("  (~$%.4f)", cost)
		}
		fmt.Println(line)
		return true
	case input == "/compact":
		before := agent.EstimateTokens((*assistant).Messages())
		changed := (*assistant).Compact()
		after := agent.EstimateTokens((*assistant).Messages())
		if changed {
			fmt.Printf("Compressed: %d -> %d approx tokens\n", before, after)
		} else {
			fmt.Printf("Nothing to compress (%d approx tokens)\n", before)
		}
		return true
	case input == "/diff":
		files := (*assistant).ChangedFiles()
		if len(files) == 0 {
			fmt.Println("No files modified this session.")
			return true
		}
		fmt.Printf("Files modified this session (%d):\n", len(files))
		for _, file := range files {
			fmt.Printf("  %s\n", file)
		}
		return true
	case input == "/save":
		id, err := agent.SaveSession((*assistant).Messages(), cfg.Model, "")
		if err != nil {
			fmt.Printf("Error saving session: %v\n", err)
			return true
		}
		fmt.Printf("Session saved: %s\n", id)
		fmt.Printf("Resume with: mini-coder chat -r %s\n", id)
		return true
	case input == "/sessions":
		sessions := agent.ListSessions()
		if len(sessions) == 0 {
			fmt.Println("No saved sessions.")
			return true
		}
		for _, session := range sessions {
			fmt.Printf("  %s (%s, %s) %s\n", session.ID, session.Model, session.SavedAt, session.Preview)
		}
		return true
	case input == "/tools":
		for _, info := range (*assistant).ToolInfos() {
			fmt.Printf("  %s - %s\n", info.Name, info.Desc)
		}
		return true
	case shouldExit(input):
		fmt.Println("Bye.")
		return true
	default:
		return false
	}
}

func shouldExit(input string) bool {
	switch strings.ToLower(strings.TrimSpace(input)) {
	case "/exit", "/quit", "exit", "quit":
		return true
	default:
		return false
	}
}

func printChatHelp() {
	fmt.Println("Commands:")
	fmt.Println("  /help          Show this help")
	fmt.Println("  /reset         Clear conversation history")
	fmt.Println("  /model         Show current model")
	fmt.Println("  /model <name>  Switch model and reset conversation")
	fmt.Println("  /tokens        Show token usage when provider returns it")
	fmt.Println("  /compact       Compress conversation context")
	fmt.Println("  /diff          Show files modified this session")
	fmt.Println("  /save          Save current session")
	fmt.Println("  /sessions      List saved sessions")
	fmt.Println("  /tools         List available tools")
	fmt.Println("  /exit          Exit MiniCoder")
}

func compactArgs(args string) string {
	args = strings.Join(strings.Fields(args), " ")
	if len(args) <= 120 {
		return args
	}
	return args[:117] + "..."
}

func isTerminal() bool {
	info, err := os.Stdin.Stat()
	return err == nil && (info.Mode()&os.ModeCharDevice) != 0
}

func historyPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".minicoder_history"
	}
	return filepath.Join(home, ".minicoder_history")
}

func recreateAgent(ctx context.Context, cfg agent.Config, messages []*schema.Message) (*agent.Agent, error) {
	assistant, err := agent.NewDefault(ctx, cfg)
	if err != nil {
		return nil, err
	}
	assistant.SetMessages(messages)
	return assistant, nil
}
