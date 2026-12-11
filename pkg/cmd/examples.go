package cmd

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/debipro/cli/pkg/repo"
)

// Overridden in tests.
var (
	examplesManifestURL = "https://raw.githubusercontent.com/debipro/examples/main/examples.json"
	examplesArchiveURL  = "https://codeload.github.com/debipro/examples/tar.gz/refs/heads/main"
)

const (
	examplesRepoURL     = "https://github.com/debipro/examples"
	examplesDemoURL     = "https://examples.debi.pro"
	examplesLocalURL    = "http://localhost:3000"
	examplesDefaultDir  = "debi-examples"
	examplesEnvTemplate = ".env.example"
	examplesEnvFile     = ".env"
)

type examplesManifest struct {
	Examples []example `json:"examples"`
}

type example struct {
	ID                  string       `json:"id"`
	Path                string       `json:"path"`
	Title               string       `json:"title"`
	Summary             string       `json:"summary"`
	Integration         string       `json:"integration"`
	UseCases            []string     `json:"use_cases"`
	PaymentMethods      []string     `json:"payment_methods"`
	DebiAPI             []string     `json:"debi_api"`
	Webhooks            []string     `json:"webhooks"`
	Env                 []exampleEnv `json:"env"`
	AccountRequirements []string     `json:"account_requirements"`
	Status              string       `json:"status"`
	URL                 string       `json:"url"`
}

type exampleEnv struct {
	Name     string `json:"name"`
	Required bool   `json:"required"`
}

func (a *App) examplesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "examples",
		Short: "Browse and download Debi's reference integrations",
		Long: "Debi's examples are one Next.js app with a working flow per folder: hosted\n" +
			"checkout, one-time payment, subscription and customer portal. See them\n" +
			"running at " + examplesDemoURL + " and the code at " + examplesRepoURL + ".",
	}
	cmd.AddCommand(a.examplesListCmd(), a.examplesInfoCmd(), a.examplesInitCmd())
	return cmd
}

func (a *App) examplesListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the available examples",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			raw, manifest, err := fetchExamplesManifest()
			if err != nil {
				return err
			}
			if a.jsonFlag {
				return a.printRaw(raw)
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			for _, e := range manifest.Examples {
				fmt.Fprintf(w, "%s\t%s\n", e.ID, e.Summary)
			}
			if err := w.Flush(); err != nil {
				return err
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "\nDetails: debi examples info <id>. Download them all: debi examples init.\n")
			return nil
		},
	}
}

func (a *App) examplesInfoCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "info <id>",
		Short: "Show what an example does, which API calls it makes and what it needs",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, manifest, err := fetchExamplesManifest()
			if err != nil {
				return err
			}
			e, ok := manifest.find(args[0])
			if !ok {
				return fmt.Errorf("unknown example %q (see `debi examples list`)", args[0])
			}
			if a.jsonFlag {
				body, err := json.Marshal(e)
				if err != nil {
					return err
				}
				return a.printRaw(body)
			}
			printExample(cmd.OutOrStdout(), e)
			return nil
		},
	}
}

func (a *App) examplesInitCmd() *cobra.Command {
	var publishableKey string

	cmd := &cobra.Command{
		Use:   "init [directory]",
		Short: "Download the examples app and write its .env with your sandbox keys",
		Long: "Downloads the examples app from " + examplesRepoURL + " into a new\n" +
			"directory (default: " + examplesDefaultDir + ") and writes its .env. The secret key\n" +
			"comes from `debi login` and must be a sandbox key (sk_test_...). The\n" +
			"publishable key (pk_test_...) is read from --publishable-key or asked for.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := examplesDefaultDir
			if len(args) == 1 {
				dir = args[0]
			}
			if err := ensureEmptyDir(dir); err != nil {
				return err
			}

			values := map[string]string{}
			if key, err := a.ResolveAPIKey(); err != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), "No API key found; run `debi login` and set DEBI_SECRET_KEY in .env yourself.")
			} else if !strings.HasPrefix(key, "sk_test_") {
				fmt.Fprintln(cmd.ErrOrStderr(), "Your active key is not a sandbox key; leaving DEBI_SECRET_KEY empty. Use an sk_test_ key for the examples.")
			} else {
				values["DEBI_SECRET_KEY"] = key
			}

			if publishableKey == "" {
				publishableKey = promptLine(cmd, "Publishable key (pk_test_..., Enter to skip): ")
			}
			if publishableKey != "" {
				if !strings.HasPrefix(publishableKey, "pk_test_") {
					return fmt.Errorf("the examples need a sandbox publishable key (pk_test_...)")
				}
				values["NEXT_PUBLIC_DEBI_PUBLIC_KEY"] = publishableKey
			}

			fmt.Fprintf(cmd.ErrOrStderr(), "Downloading %s into %s...\n", examplesRepoURL, dir)
			if _, err := repo.DownloadTarGz(withContext(), examplesArchiveURL, "", dir); err != nil {
				return err
			}

			template, err := os.ReadFile(filepath.Join(dir, examplesEnvTemplate))
			if err != nil {
				return fmt.Errorf("reading %s: %w", examplesEnvTemplate, err)
			}
			env := renderEnv(string(template), values)
			if err := os.WriteFile(filepath.Join(dir, examplesEnvFile), []byte(env), 0o600); err != nil {
				return err
			}

			printExamplesNextSteps(cmd.OutOrStdout(), dir, envValue(env, "DEBI_WEBHOOK_SECRET"), values)
			return nil
		},
	}

	cmd.Flags().StringVar(&publishableKey, "publishable-key", "", "sandbox publishable key (pk_test_...) for the card and CBU forms")
	return cmd
}

func fetchExamplesManifest() ([]byte, *examplesManifest, error) {
	raw, err := repo.Fetch(withContext(), examplesManifestURL)
	if err != nil {
		return nil, nil, fmt.Errorf("fetching the examples list: %w", err)
	}
	var manifest examplesManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, nil, fmt.Errorf("parsing examples.json: %w", err)
	}
	return raw, &manifest, nil
}

func (m *examplesManifest) find(id string) (example, bool) {
	for _, e := range m.Examples {
		if e.ID == id {
			return e, true
		}
	}
	return example{}, false
}

func printExample(out io.Writer, e example) {
	fmt.Fprintf(out, "%s (%s)\n\n%s\n\n", e.Title, e.ID, e.Summary)
	fmt.Fprintf(out, "Demo:         %s%s\n", examplesDemoURL, e.URL)
	fmt.Fprintf(out, "Code:         %s/tree/main/%s\n", examplesRepoURL, e.Path)
	fmt.Fprintf(out, "Integration:  %s\n", e.Integration)
	fmt.Fprintf(out, "Payment:      %s\n", strings.Join(e.PaymentMethods, ", "))
	fmt.Fprintf(out, "Webhooks:     %s\n", strings.Join(e.Webhooks, ", "))
	var env []string
	for _, v := range e.Env {
		if v.Required {
			env = append(env, v.Name)
		}
	}
	fmt.Fprintf(out, "Needs:        %s\n", strings.Join(env, ", "))
	for _, r := range e.AccountRequirements {
		fmt.Fprintf(out, "Account:      %s\n", r)
	}
	fmt.Fprintln(out, "\nAPI calls:")
	for _, call := range e.DebiAPI {
		fmt.Fprintf(out, "  %s\n", call)
	}
	fmt.Fprintf(out, "\nUse cases: %s\n", strings.Join(e.UseCases, ", "))
}

func printExamplesNextSteps(out io.Writer, dir, webhookSecret string, values map[string]string) {
	fmt.Fprintf(out, "\nDone! The examples app is in %s.\n\n", dir)
	if values["DEBI_SECRET_KEY"] == "" || values["NEXT_PUBLIC_DEBI_PUBLIC_KEY"] == "" {
		fmt.Fprintf(out, "First fill in the missing keys in %s/%s (https://debi.pro/dashboard/developers).\n\n", dir, examplesEnvFile)
	}
	fmt.Fprintf(out, "  cd %s\n", dir)
	fmt.Fprintln(out, "  npm install")
	fmt.Fprintln(out, "  npm run dev")
	fmt.Fprintln(out, "\nIn another terminal, forward webhooks to the app:")
	fmt.Fprintf(out, "  debi events tail --forward-to %s/api/webhooks --webhook-secret %s\n", examplesLocalURL, webhookSecret)
	fmt.Fprintf(out, "\nThen open %s. To build your own flow with an AI agent, run `debi skills install`\n", examplesLocalURL)
	fmt.Fprintln(out, "in your project and ask it for what you need; it will start from these examples.")
}

// renderEnv sets KEY=value for each entry of values on the matching
// uncommented line of a .env template, keeping everything else as is.
func renderEnv(template string, values map[string]string) string {
	lines := strings.Split(template, "\n")
	for i, line := range lines {
		name, _, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(strings.TrimSpace(name), "#") {
			continue
		}
		if value, set := values[strings.TrimSpace(name)]; set {
			lines[i] = strings.TrimSpace(name) + "=" + value
		}
	}
	return strings.Join(lines, "\n")
}

// envValue returns the value of an uncommented KEY=value line.
func envValue(env, key string) string {
	for _, line := range strings.Split(env, "\n") {
		if value, ok := strings.CutPrefix(line, key+"="); ok {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func ensureEmptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("%s already exists and is not empty", dir)
	}
	return nil
}

// promptLine reads one visible line from an interactive terminal. It returns
// "" without prompting when stdin is not a terminal.
func promptLine(cmd *cobra.Command, prompt string) string {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return ""
	}
	fmt.Fprint(cmd.ErrOrStderr(), prompt)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.TrimSpace(line)
}
