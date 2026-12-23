package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/adapter"
	"github.com/tangchengxiang666/DocSync/internal/adapter/apifox"
	"github.com/tangchengxiang666/DocSync/internal/adapter/apipost"
	"github.com/tangchengxiang666/DocSync/internal/adapter/postman"
	"github.com/tangchengxiang666/DocSync/internal/adapter/yapi"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/patch"
	"github.com/tangchengxiang666/DocSync/internal/runner"
)

func mcpDocSource(args toolArgs) runner.DocSource {
	return runner.DocSource{
		SpecFile: args.Spec, SpecURL: args.SpecURL,
		ApifoxProjectID: args.ApifoxProjectID, ApifoxModuleID: args.ApifoxModuleID, ApifoxToken: args.ApifoxToken, ApifoxBaseURL: args.ApifoxBaseURL,
		PostmanCollection: args.PostmanCollection, PostmanAPIKey: args.PostmanAPIKey, PostmanBaseURL: args.PostmanBaseURL,
		YApiURL: args.YApiURL, YApiToken: args.YApiToken, YApiProject: args.YApiProject, YApiCat: args.YApiCat,
		ApiPostProject: args.ApiPostProjectID, ApiPostToken: args.ApiPostToken, ApiPostURL: args.ApiPostURL,
	}
}

func (s *Server) syncAPIDocs(args toolArgs, lang string, rules diff.FilterRules) (*toolResult, error) {
	platform := strings.ToLower(strings.TrimSpace(args.Platform))
	if platform == "" || platform == "auto" {
		platform = detectMCPPlatform(args)
	}
	if platform == "" {
		return nil, fmt.Errorf("could not detect sync platform; set platform or configure apifox/postman/yapi/apipost in config")
	}
	dryRun := true
	if args.DryRun != nil {
		dryRun = *args.DryRun
	}
	code, scoped, err := runner.ParseCode(runner.ScanOptions{
		Src: args.Src, Lang: lang, GitDiffBase: args.GitDiffBase, GitStaged: args.GitStaged,
	})
	if err != nil {
		return nil, err
	}
	doc, err := runner.LoadDoc(mcpDocSource(args))
	if err != nil {
		return nil, err
	}
	b, sum, err := runner.PatchWithRules(code, doc, scoped, rules, patch.Options{
		Format: "json", Endpoints: args.Endpoints, FieldDescriptions: args.FieldDescriptions,
	})
	if err != nil {
		return nil, err
	}
	if sum.Count == 0 {
		return &toolResult{Content: []contentBlock{{Type: "text", Text: "No drifted endpoints to sync."}}, IsError: false}, nil
	}
	opts := adapter.SyncOptions{
		TargetFolderPath: args.TargetFolderPath,
		TargetFolderID:   args.TargetFolderID,
		YApiCat:          args.YApiCat,
		YApiMerge:        args.YApiMerge,
		DryRun:           dryRun,
	}
	var res *adapter.SyncResult
	var syncErr error
	switch platform {
	case "apifox":
		res, syncErr = (&apifox.Client{
			ProjectID: args.ApifoxProjectID, ModuleID: args.ApifoxModuleID, Token: args.ApifoxToken, BaseURL: args.ApifoxBaseURL,
		}).Sync(context.Background(), b, opts)
	case "postman":
		res, syncErr = (&postman.Client{Collection: args.PostmanCollection, APIKey: args.PostmanAPIKey, BaseURL: args.PostmanBaseURL}).Sync(context.Background(), b, opts)
	case "yapi":
		res, syncErr = (&yapi.Client{BaseURL: args.YApiURL, Token: args.YApiToken, ProjectID: args.YApiProject, Cat: args.YApiCat, Merge: args.YApiMerge}).Sync(context.Background(), b, opts)
	case "apipost":
		res, syncErr = (&apipost.Client{ProjectID: args.ApiPostProjectID, Token: args.ApiPostToken, BaseURL: args.ApiPostURL}).Sync(context.Background(), b, opts)
	case "spec":
		if strings.TrimSpace(args.Spec) == "" {
			return nil, fmt.Errorf("spec file is required for platform spec")
		}
		if dryRun {
			res = &adapter.SyncResult{Preview: true, Updated: sum.Count}
		} else if err := patch.ApplyToSpecFile(args.Spec, b); err != nil {
			return nil, err
		} else {
			res = &adapter.SyncResult{Updated: sum.Count}
		}
	default:
		return nil, fmt.Errorf("unsupported platform %q", platform)
	}
	if syncErr != nil {
		return nil, syncErr
	}
	out, _ := json.MarshalIndent(res, "", "  ")
	return &toolResult{Content: []contentBlock{{Type: "text", Text: string(out)}}, IsError: false}, nil
}

func detectMCPPlatform(args toolArgs) string {
	if args.ApifoxProjectID != "" {
		return "apifox"
	}
	if args.PostmanCollection != "" {
		return "postman"
	}
	if args.YApiURL != "" {
		return "yapi"
	}
	if args.ApiPostProjectID != "" {
		return "apipost"
	}
	if args.Spec != "" {
		return "spec"
	}
	return ""
}