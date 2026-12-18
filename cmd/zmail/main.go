package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pablodz/zmail/internal/config"
	"github.com/pablodz/zmail/internal/zoho"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "zmail: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		usage()
		return nil
	}
	cmd, rest := args[0], args[1:]
	ctx := context.Background()
	switch cmd {
	case "accounts":
		return cmdAccounts()
	case "auth":
		return cmdAuth(ctx, rest)
	case "folders":
		return cmdFolders(ctx, rest)
	case "list":
		return cmdList(ctx, rest)
	case "search":
		return cmdSearch(ctx, rest)
	case "read":
		return cmdRead(ctx, rest)
	case "draft":
		return cmdDraft(ctx, rest)
	default:
		usage()
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `zmail - multi-account Zoho Mail CLI (read-only + drafts)

Usage:
  zmail accounts
  zmail auth    --account NAME --client-id ID --client-secret SECRET --code CODE [--region com]
  zmail folders --account NAME [--json]
  zmail list    --account NAME [--folder ID] [--limit 20] [--json]
  zmail search  --account NAME --query QUERY [--limit 20] [--json]
  zmail read    --account NAME --folder ID --id MESSAGE_ID [--json]
  zmail draft   --account NAME --to ADDR --subject TEXT [--body TEXT | --body-file PATH] [--from ADDR] [--cc ADDR] [--bcc ADDR] [--html] [--json]`)
}

func requireAccount(name string) (config.Account, error) {
	if strings.TrimSpace(name) == "" {
		return config.Account{}, errors.New("--account is required (there is no default account)")
	}
	return config.Load(name)
}

func cmdAccounts() error {
	names, err := config.List()
	if err != nil {
		return err
	}
	if len(names) == 0 {
		fmt.Println("No accounts configured.")
		return nil
	}
	for _, n := range names {
		acc, err := config.Load(n)
		if err != nil {
			fmt.Printf("%s\t(error: %v)\n", n, err)
			continue
		}
		fmt.Printf("%s\t%s\t(region: %s)\n", acc.Name, acc.Email, acc.Region)
	}
	return nil
}

func cmdAuth(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("auth", flag.ContinueOnError)
	account := fs.String("account", "", "account profile name")
	region := fs.String("region", "com", "Zoho data center suffix (com, eu, in, com.au, jp, ca)")
	clientID := fs.String("client-id", "", "Zoho OAuth client ID (or ZMAIL_CLIENT_ID)")
	clientSecret := fs.String("client-secret", "", "Zoho OAuth client secret (or ZMAIL_CLIENT_SECRET)")
	code := fs.String("code", "", "Zoho Self Client authorization code (or ZMAIL_CODE)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := config.ValidateName(*account); err != nil {
		return err
	}
	cid := firstNonEmpty(*clientID, os.Getenv("ZMAIL_CLIENT_ID"))
	csec := firstNonEmpty(*clientSecret, os.Getenv("ZMAIL_CLIENT_SECRET"))
	cd := firstNonEmpty(*code, os.Getenv("ZMAIL_CODE"))
	if cid == "" || csec == "" || cd == "" {
		return errors.New("--client-id, --client-secret, and --code are required (or ZMAIL_CLIENT_ID, ZMAIL_CLIENT_SECRET, ZMAIL_CODE)")
	}
	c := zoho.NewClient(config.Account{
		Name:         *account,
		Region:       *region,
		ClientID:     cid,
		ClientSecret: csec,
	})
	if err := c.ExchangeCode(ctx, cd); err != nil {
		return err
	}
	p, _ := config.Path(*account)
	fmt.Printf("Configured account %q (%s) in %s\n", c.Account.Name, c.Account.Email, p)
	return nil
}

func cmdFolders(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("folders", flag.ContinueOnError)
	account := fs.String("account", "", "account profile name")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	acc, err := requireAccount(*account)
	if err != nil {
		return err
	}
	folders, err := zoho.NewClient(acc).ListFolders(ctx)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(folders)
	}
	for _, f := range folders {
		fmt.Printf("%s\t%s\t(total=%d unread=%d)\n", f.FolderID, f.FolderName, f.MessageCount, f.UnreadCount)
	}
	return nil
}

func cmdList(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	account := fs.String("account", "", "account profile name")
	folderID := fs.String("folder", "", "folder ID")
	limit := fs.Int("limit", 20, "max messages")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	acc, err := requireAccount(*account)
	if err != nil {
		return err
	}
	msgs, err := zoho.NewClient(acc).ListMessages(ctx, *folderID, *limit)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(msgs)
	}
	printMessages(msgs)
	return nil
}

func cmdSearch(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	account := fs.String("account", "", "account profile name")
	query := fs.String("query", "", "Zoho searchKey query")
	limit := fs.Int("limit", 20, "max messages")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*query) == "" {
		return errors.New("--query is required")
	}
	acc, err := requireAccount(*account)
	if err != nil {
		return err
	}
	msgs, err := zoho.NewClient(acc).SearchMessages(ctx, *query, *limit)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(msgs)
	}
	printMessages(msgs)
	return nil
}

func cmdRead(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("read", flag.ContinueOnError)
	account := fs.String("account", "", "account profile name")
	folderID := fs.String("folder", "", "folder ID")
	msgID := fs.String("id", "", "message ID")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *folderID == "" || *msgID == "" {
		return errors.New("--folder and --id are required")
	}
	acc, err := requireAccount(*account)
	if err != nil {
		return err
	}
	content, err := zoho.NewClient(acc).ReadMessage(ctx, *folderID, *msgID)
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(content)
	}
	fmt.Println(content.Content)
	return nil
}

func cmdDraft(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("draft", flag.ContinueOnError)
	account := fs.String("account", "", "account profile name")
	from := fs.String("from", "", "from address (defaults to account primary email)")
	to := fs.String("to", "", "recipient address")
	cc := fs.String("cc", "", "CC addresses")
	bcc := fs.String("bcc", "", "BCC addresses")
	subject := fs.String("subject", "", "email subject")
	body := fs.String("body", "", "email body")
	bodyFile := fs.String("body-file", "", "read body from file (use '-' for stdin)")
	asHTML := fs.Bool("html", false, "send content as HTML")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*to) == "" || strings.TrimSpace(*subject) == "" {
		return errors.New("--to and --subject are required")
	}
	text := *body
	if *bodyFile != "" {
		var raw []byte
		var err error
		if *bodyFile == "-" {
			raw, err = io.ReadAll(os.Stdin)
		} else {
			raw, err = os.ReadFile(*bodyFile)
		}
		if err != nil {
			return err
		}
		text = string(raw)
	}
	acc, err := requireAccount(*account)
	if err != nil {
		return err
	}
	format := "plaintext"
	if *asHTML {
		format = "html"
	}
	res, err := zoho.NewClient(acc).CreateDraft(ctx, zoho.DraftInput{
		From:    *from,
		To:      *to,
		CC:      *cc,
		BCC:     *bcc,
		Subject: *subject,
		Body:    text,
		Format:  format,
	})
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(res)
	}
	fmt.Printf("Draft saved (id=%s, to=%s, subject=%q)\n", res.MessageID, res.ToAddress, res.Subject)
	return nil
}

func printMessages(msgs []zoho.MessageSummary) {
	if len(msgs) == 0 {
		fmt.Println("No messages found.")
		return
	}
	for _, m := range msgs {
		fmt.Printf("%s\t%s\t%s\t%s\n", m.FolderID, m.MessageID, m.FromAddress, m.Subject)
	}
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
