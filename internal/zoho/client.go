package zoho

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/pablodz/zmail/internal/config"
)

type Client struct {
	Account     config.Account
	HTTP        *http.Client
	AccountsURL string
	MailURL     string
	SaveAccount func(config.Account) error
}

type AccountInfo struct {
	AccountID           string `json:"accountId"`
	PrimaryEmailAddress string `json:"primaryEmailAddress"`
	DisplayName         string `json:"displayName"`
}

type Folder struct {
	FolderID     string `json:"folderId"`
	FolderName   string `json:"folderName"`
	MessageCount int    `json:"messageCount"`
	UnreadCount  int    `json:"unreadCount"`
}

type MessageSummary struct {
	MessageID    string `json:"messageId"`
	FolderID     string `json:"folderId"`
	Subject      string `json:"subject"`
	FromAddress  string `json:"fromAddress"`
	ToAddress    string `json:"toAddress"`
	Sender       string `json:"sender"`
	ReceivedTime string `json:"receivedTime"`
	Summary      string `json:"summary"`
	Status       string `json:"status"`
}

type MessageContent struct {
	MessageID json.Number `json:"messageId"`
	Content   string      `json:"content"`
}

type DraftInput struct {
	From    string
	To      string
	CC      string
	BCC     string
	Subject string
	Body    string
	Format  string
}

type DraftResult struct {
	MessageID string `json:"messageId"`
	Subject   string `json:"subject"`
	ToAddress string `json:"toAddress"`
}

func NewClient(acc config.Account) *Client {
	region := acc.Region
	if region == "" {
		region = "com"
	}
	return &Client{
		Account:     acc,
		HTTP:        &http.Client{Timeout: 30 * time.Second},
		AccountsURL: "https://accounts.zoho." + region,
		MailURL:     "https://mail.zoho." + region,
		SaveAccount: config.Save,
	}
}

func (c *Client) ExchangeCode(ctx context.Context, code string) error {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {c.Account.ClientID},
		"client_secret": {c.Account.ClientSecret},
		"code":          {strings.TrimSpace(code)},
	}
	var out struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		Error        string `json:"error"`
	}
	if err := c.postForm(ctx, c.AccountsURL+"/oauth/v2/token", form, &out); err != nil {
		return err
	}
	if out.Error != "" {
		return fmt.Errorf("zoho oauth error: %s", out.Error)
	}
	if out.RefreshToken == "" {
		return fmt.Errorf("zoho oauth did not return a refresh_token")
	}
	c.Account.AccessToken = out.AccessToken
	c.Account.RefreshToken = out.RefreshToken
	if out.ExpiresIn > 0 {
		c.Account.ExpiresAt = time.Now().UTC().Add(time.Duration(out.ExpiresIn-60) * time.Second)
	}
	info, err := c.GetAccount(ctx)
	if err != nil {
		return err
	}
	c.Account.AccountID = info.AccountID
	c.Account.Email = info.PrimaryEmailAddress
	if c.SaveAccount != nil {
		return c.SaveAccount(c.Account)
	}
	return nil
}

func (c *Client) ensureToken(ctx context.Context) (string, error) {
	if c.Account.AccessToken != "" && time.Now().UTC().Before(c.Account.ExpiresAt) {
		return c.Account.AccessToken, nil
	}
	if c.Account.RefreshToken == "" {
		return "", fmt.Errorf("missing refresh_token for account %q", c.Account.Name)
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {c.Account.ClientID},
		"client_secret": {c.Account.ClientSecret},
		"refresh_token": {c.Account.RefreshToken},
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Error       string `json:"error"`
	}
	if err := c.postForm(ctx, c.AccountsURL+"/oauth/v2/token", form, &out); err != nil {
		return "", err
	}
	if out.Error != "" {
		return "", fmt.Errorf("zoho token refresh error: %s", out.Error)
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("zoho token refresh returned empty access_token")
	}
	c.Account.AccessToken = out.AccessToken
	ttl := out.ExpiresIn
	if ttl <= 60 {
		ttl = 3600
	}
	c.Account.ExpiresAt = time.Now().UTC().Add(time.Duration(ttl-60) * time.Second)
	if c.SaveAccount != nil {
		_ = c.SaveAccount(c.Account)
	}
	return c.Account.AccessToken, nil
}

func (c *Client) GetAccount(ctx context.Context) (AccountInfo, error) {
	var resp struct {
		Data []AccountInfo `json:"data"`
	}
	if err := c.apiJSON(ctx, http.MethodGet, "/api/accounts", nil, &resp); err != nil {
		return AccountInfo{}, err
	}
	if len(resp.Data) == 0 {
		return AccountInfo{}, fmt.Errorf("no zoho mail accounts returned")
	}
	return resp.Data[0], nil
}

func (c *Client) ListFolders(ctx context.Context) ([]Folder, error) {
	if err := c.ensureAccountID(ctx); err != nil {
		return nil, err
	}
	var resp struct {
		Data []Folder `json:"data"`
	}
	path := fmt.Sprintf("/api/accounts/%s/folders", url.PathEscape(c.Account.AccountID))
	if err := c.apiJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

func (c *Client) ListMessages(ctx context.Context, folderID string, limit int) ([]MessageSummary, error) {
	if err := c.ensureAccountID(ctx); err != nil {
		return nil, err
	}
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if folderID != "" {
		q.Set("folderId", folderID)
	}
	var resp struct {
		Data []MessageSummary `json:"data"`
	}
	path := fmt.Sprintf("/api/accounts/%s/messages/view?%s", url.PathEscape(c.Account.AccountID), q.Encode())
	if err := c.apiJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

func (c *Client) SearchMessages(ctx context.Context, query string, limit int) ([]MessageSummary, error) {
	if err := c.ensureAccountID(ctx); err != nil {
		return nil, err
	}
	q := url.Values{"searchKey": {query}}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var resp struct {
		Data []MessageSummary `json:"data"`
	}
	path := fmt.Sprintf("/api/accounts/%s/messages/search?%s", url.PathEscape(c.Account.AccountID), q.Encode())
	if err := c.apiJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

func (c *Client) ReadMessage(ctx context.Context, folderID, messageID string) (MessageContent, error) {
	if err := c.ensureAccountID(ctx); err != nil {
		return MessageContent{}, err
	}
	var resp struct {
		Data MessageContent `json:"data"`
	}
	path := fmt.Sprintf("/api/accounts/%s/folders/%s/messages/%s/content",
		url.PathEscape(c.Account.AccountID),
		url.PathEscape(folderID),
		url.PathEscape(messageID),
	)
	if err := c.apiJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return MessageContent{}, err
	}
	return resp.Data, nil
}

func (c *Client) CreateDraft(ctx context.Context, in DraftInput) (DraftResult, error) {
	if err := c.ensureAccountID(ctx); err != nil {
		return DraftResult{}, err
	}
	from := in.From
	if from == "" {
		from = c.Account.Email
	}
	format := in.Format
	if format == "" {
		format = "plaintext"
	}
	payload := map[string]string{
		"fromAddress": from,
		"toAddress":   in.To,
		"subject":     in.Subject,
		"content":     in.Body,
		"mailFormat":  format,
		"mode":        "draft",
	}
	if in.CC != "" {
		payload["ccAddress"] = in.CC
	}
	if in.BCC != "" {
		payload["bccAddress"] = in.BCC
	}
	var resp struct {
		Data DraftResult `json:"data"`
	}
	path := fmt.Sprintf("/api/accounts/%s/messages", url.PathEscape(c.Account.AccountID))
	if err := c.apiJSON(ctx, http.MethodPost, path, payload, &resp); err != nil {
		return DraftResult{}, err
	}
	return resp.Data, nil
}

func (c *Client) ensureAccountID(ctx context.Context) error {
	if c.Account.AccountID != "" {
		return nil
	}
	info, err := c.GetAccount(ctx)
	if err != nil {
		return err
	}
	c.Account.AccountID = info.AccountID
	c.Account.Email = info.PrimaryEmailAddress
	if c.SaveAccount != nil {
		_ = c.SaveAccount(c.Account)
	}
	return nil
}

func (c *Client) postForm(ctx context.Context, endpoint string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d from %s: %s", res.StatusCode, endpoint, strings.TrimSpace(string(raw)))
	}
	return json.Unmarshal(raw, out)
}

func (c *Client) apiJSON(ctx context.Context, method, path string, body any, out any) error {
	tok, err := c.ensureToken(ctx)
	if err != nil {
		return err
	}
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.MailURL+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Zoho-oauthtoken "+tok)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d %s %s: %s", res.StatusCode, method, path, strings.TrimSpace(string(raw)))
	}
	return json.Unmarshal(raw, out)
}
