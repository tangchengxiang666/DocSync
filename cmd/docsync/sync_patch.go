package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/adapter"
	"github.com/tangchengxiang666/DocSync/internal/patch"
	"github.com/tangchengxiang666/DocSync/internal/adapter/apifox"
	"github.com/tangchengxiang666/DocSync/internal/adapter/apipost"
	"github.com/tangchengxiang666/DocSync/internal/adapter/postman"
	"github.com/tangchengxiang666/DocSync/internal/adapter/yapi"
)

type patchSyncOpts struct {
	apifox  bool
	postman bool
	yapi    bool
	apipost bool
	auto    bool
}

func (p patchSyncOpts) anyEnabled() bool {
	return p.auto || p.apifox || p.postman || p.yapi || p.apipost
}

func (p patchSyncOpts) validate() error {
	n := 0
	for _, b := range []bool{p.apifox, p.postman, p.yapi, p.apipost} {
		if b {
			n++
		}
	}
	if n > 1 {
		return fmt.Errorf("only one of --sync-apifox, --sync-postman, --sync-yapi, --sync-apipost may be set")
	}
	if p.auto && n > 0 {
		return fmt.Errorf("--sync cannot be combined with explicit --sync-<platform> flags")
	}
	return nil
}

func (p patchSyncOpts) resolvePlatform(sf sourceFlags) (string, error) {
	if p.apifox {
		return "apifox", nil
	}
	if p.postman {
		return "postman", nil
	}
	if p.yapi {
		return "yapi", nil
	}
	if p.apipost {
		return "apipost", nil
	}
	if p.auto {
		if sf.spec != "" {
			return "spec", nil
		}
		if sf.apifoxProject != "" {
			return "apifox", nil
		}
		if sf.postmanCollection != "" {
			return "postman", nil
		}
		if sf.yapiURL != "" {
			return "yapi", nil
		}
		if sf.apipostProject != "" {
			return "apipost", nil
		}
		return "", fmt.Errorf("--sync requires a configured document platform in flags or .docsyncrc.yaml")
	}
	return "", nil
}

func runPlatformSync(ctx context.Context, platform string, sf sourceFlags, importJSON []byte, targetFolder int, targetFolderPath, overwriteBehavior, yapiMerge, apipostOverwrite string, dryRun bool) error {
	syncOpts := adapter.SyncOptions{
		TargetFolderPath:  targetFolderPath,
		YApiCat:           firstNonEmpty(sf.yapiCat, targetFolderPath),
		YApiMerge:         yapiMerge,
		OverwriteBehavior: firstNonEmpty(apipostOverwrite, overwriteBehavior),
		DryRun:            dryRun,
	}
	switch platform {
	case "spec":
		if sf.spec == "" {
			return fmt.Errorf("local --spec file is required for spec sync")
		}
		if dryRun {
			return nil
		}
		return patch.ApplyToSpecFile(sf.spec, importJSON)
	case "apifox":
		if sf.apifoxProject == "" {
			return fmt.Errorf("apifox project is required for sync")
		}
		_, err := (&apifox.Client{
			ProjectID: sf.apifoxProject, ModuleID: sf.apifoxModule, Token: sf.apifoxToken, BaseURL: sf.apifoxBaseURL,
		}).Sync(ctx, importJSON, adapter.SyncOptions{
			TargetFolderID:    targetFolder,
			OverwriteBehavior: overwriteBehavior,
			DryRun:            dryRun,
		})
		return err
	case "postman":
		if sf.postmanCollection == "" {
			return fmt.Errorf("postman collection is required for sync")
		}
		if targetFolderPath == "" {
			targetFolderPath = sf.postmanTargetFolder
		}
		syncOpts.TargetFolderPath = targetFolderPath
		_, err := (&postman.Client{
			Collection: collPath(sf), APIKey: sf.postmanAPIKey, BaseURL: sf.postmanBaseURL, Workspace: sf.postmanWorkspace, CacheTTL: sf.resolvedCacheTTL(),
		}).Sync(ctx, importJSON, syncOpts)
		return err
	case "yapi":
		if sf.yapiURL == "" {
			return fmt.Errorf("yapi url is required for sync")
		}
		_, err := (&yapi.Client{
			BaseURL: sf.yapiURL, Token: sf.yapiToken, ProjectID: sf.yapiProject, Cat: sf.yapiCat, Merge: yapiMerge, CacheTTL: sf.resolvedCacheTTL(),
		}).Sync(ctx, importJSON, syncOpts)
		return err
	case "apipost":
		if sf.apipostProject == "" {
			return fmt.Errorf("apipost project is required for sync")
		}
		if targetFolderPath == "" {
			targetFolderPath = sf.apipostTargetFolder
		}
		syncOpts.TargetFolderPath = targetFolderPath
		_, err := (&apipost.Client{
			ProjectID: sf.apipostProject, Token: sf.apipostToken, BaseURL: sf.apipostURL, OverwriteBehavior: apipostOverwrite, CacheTTL: sf.resolvedCacheTTL(),
		}).Sync(ctx, importJSON, syncOpts)
		return err
	default:
		return fmt.Errorf("unknown sync platform %q", platform)
	}
}

func collPath(sf sourceFlags) string {
	return sf.postmanCollection
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}