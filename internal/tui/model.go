package tui

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/tangchengxiang666/DocSync/internal/adapter"
	"github.com/tangchengxiang666/DocSync/internal/adapter/apifox"
	"github.com/tangchengxiang666/DocSync/internal/adapter/apipost"
	"github.com/tangchengxiang666/DocSync/internal/adapter/postman"
	"github.com/tangchengxiang666/DocSync/internal/adapter/yapi"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/fileutil"
	"github.com/tangchengxiang666/DocSync/internal/i18n"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/patch"
	"github.com/tangchengxiang666/DocSync/internal/reporter"
)

// Options configures the interactive TUI session.
type Options struct {
	Version             string
	Code                *ir.Contract
	Doc                 *ir.Contract
	Report              *diff.Report
	Lang                i18n.Lang
	ApifoxProject       string
	ApifoxModuleID      int
	ApifoxTargetFolder  int
	ApifoxToken         string
	ApifoxBaseURL       string
	SyncPlatform        string
	PostmanCollection   string
	PostmanAPIKey       string
	PostmanBaseURL      string
	PostmanTargetFolder string
	YApiURL             string
	YApiToken           string
	YApiProject         int
	YApiCat             string
	YApiMerge           string
	ApiPostProject      string
	ApiPostToken        string
	ApiPostURL          string
	ApiPostTargetFolder string
	ExportPath          string
	SpecPath            string
}

type filterMode int

const (
	filterAll filterMode = iota
	filterBreaking
	filterWarning
	filterZombie
)

type syncResultMsg struct {
	count int
	err   error
}

type syncTickMsg time.Time

var tuiSpinFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Model implements tea.Model for DocSync interactive drift explorer.
type Model struct {
	opts           Options
	lang           i18n.Lang
	width          int
	height         int
	cursor         int
	filter         filterMode
	searching      bool
	searchQuery    string
	showPatch      bool
	confirmSync    bool
	syncing        bool
	syncCount      int
	syncFrame      int
	syncStarted    time.Time
	editTargetStep int // 0=none, 1=moduleId, 2=folderId (Apifox), 3=folder path string (other platforms)
	editInput      string
	pendingModule  int
	resumeConfirm  bool
	selected       map[string]bool
	statusMsg      string
	statusIsError  bool
}

// NewModel creates a new Bubble Tea model.
func NewModel(opts Options) Model {
	if opts.Report == nil {
		opts.Report = &diff.Report{}
	}
	if opts.Code == nil {
		opts.Code = &ir.Contract{}
	}
	if opts.Lang == "" {
		opts.Lang = i18n.LangEN
	}
	if opts.ExportPath == "" {
		opts.ExportPath = "docsync-patch.json"
	}
	return Model{
		opts:     opts,
		lang:     opts.Lang,
		width:    110,
		height:   30,
		selected: map[string]bool{},
	}
}

// Run launches the interactive full-screen TUI.
func Run(opts Options) error {
	p := tea.NewProgram(NewModel(opts), tea.WithAltScreen())
	_, err := p.Run()
	return err
}

func (m Model) Init() tea.Cmd { return nil }

func endpointKey(ed diff.EndpointDrift) string {
	return ed.Method + " " + ed.Path
}

func (m Model) visibleEndpoints() []diff.EndpointDrift {
	q := strings.ToLower(strings.TrimSpace(m.searchQuery))
	var out []diff.EndpointDrift
	for _, ed := range m.opts.Report.Endpoints {
		switch m.filter {
		case filterBreaking:
			if ed.Severity != diff.SeverityBreaking {
				continue
			}
		case filterWarning:
			if ed.Severity != diff.SeverityWarning {
				continue
			}
		case filterZombie:
			if ed.Severity != diff.SeverityZombie {
				continue
			}
		}
		if q != "" && !strings.Contains(strings.ToLower(ed.Method+" "+ed.Path), q) {
			continue
		}
		out = append(out, ed)
	}
	return out
}

func (m Model) selectedKeys() []string {
	var keys []string
	for _, ed := range m.opts.Report.Endpoints {
		if ed.Severity == diff.SeverityZombie {
			continue
		}
		k := endpointKey(ed)
		if m.selected[k] {
			keys = append(keys, k)
		}
	}
	return keys
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case syncTickMsg:
		if !m.syncing {
			return m, nil
		}
		m.syncFrame++
		return m, syncTickCmd()

	case syncResultMsg:
		m.syncing = false
		if msg.err != nil {
			m.statusMsg = i18n.T(m.lang, "tui.sync_err", m.opts.platformDisplay(), msg.err)
			m.statusIsError = true
		} else {
			m.statusMsg = i18n.T(m.lang, "tui.sync_ok", msg.count, m.opts.platformDisplay())
			m.statusIsError = false
		}
		return m, nil

	case tea.KeyMsg:
		key := msg.String()

		if m.syncing {
			if key == "ctrl+c" {
				return m, tea.Quit
			}
			return m, nil
		}

		if m.editTargetStep == 3 {
			switch key {
			case "esc":
				m.editTargetStep = 0
				m.editInput = ""
				m.statusMsg = ""
				if m.resumeConfirm {
					m.resumeConfirm = false
					m.confirmSync = true
					m.statusMsg = m.formatConfirmSyncMsg(len(m.selectedKeys()))
					m.statusIsError = false
				}
			case "backspace":
				if len(m.editInput) > 0 {
					r := []rune(m.editInput)
					m.editInput = string(r[:len(r)-1])
				}
			case "enter":
				m.applyStringTarget(m.editInput)
				m.editTargetStep = 0
				m.editInput = ""
			default:
				for _, r := range msg.Runes {
					if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '/' || r == '_' || r == '-' || r == ' ' {
						m.editInput += string(r)
					}
				}
			}
			return m, nil
		}

		// Edit Apifox module / folder ID inline modal
		if m.editTargetStep > 0 && m.editTargetStep < 3 {
			switch key {
			case "esc":
				m.editTargetStep = 0
				m.editInput = ""
				if m.resumeConfirm {
					m.resumeConfirm = false
					m.confirmSync = true
					m.statusMsg = m.formatConfirmSyncMsg(len(m.selectedKeys()))
					m.statusIsError = false
				}
			case "backspace":
				if len(m.editInput) > 0 {
					r := []rune(m.editInput)
					m.editInput = string(r[:len(r)-1])
				}
			case "enter":
				raw := strings.TrimSpace(m.editInput)
				val := 0
				if raw != "" {
					n, err := strconv.Atoi(raw)
					if err != nil || n < 0 {
						m.statusMsg = i18n.T(m.lang, "tui.invalid_number", raw)
						m.statusIsError = true
						return m, nil
					}
					val = n
				}
				if m.editTargetStep == 1 {
					m.pendingModule = val
					m.editTargetStep = 2
					if m.opts.ApifoxTargetFolder > 0 {
						m.editInput = strconv.Itoa(m.opts.ApifoxTargetFolder)
					} else {
						m.editInput = ""
					}
					m.statusMsg = ""
					m.statusIsError = false
				} else {
					m.opts.ApifoxModuleID = m.pendingModule
					m.opts.ApifoxTargetFolder = val
					m.editTargetStep = 0
					m.editInput = ""
					if m.resumeConfirm {
						m.resumeConfirm = false
						m.confirmSync = true
						m.statusMsg = m.formatConfirmSyncMsg(len(m.selectedKeys()))
					} else {
						m.statusMsg = i18n.T(m.lang, "tui.target_updated", m.opts.ApifoxModuleID, m.opts.ApifoxTargetFolder)
					}
					m.statusIsError = false
				}
			default:
				for _, r := range msg.Runes {
					if r >= '0' && r <= '9' {
						m.editInput += string(r)
					}
				}
			}
			return m, nil
		}

		// Confirm Apifox sync modal
		if m.confirmSync {
			switch key {
			case "y", "Y", "enter":
				m.confirmSync = false
				keys := m.selectedKeys()
				m.syncing = true
				m.syncCount = len(keys)
				m.syncFrame = 0
				m.syncStarted = time.Now()
				m.statusMsg = ""
				m.statusIsError = false
				return m, tea.Batch(m.runApifoxSync(keys), syncTickCmd())
			case "m", "M":
				m.confirmSync = false
				m.resumeConfirm = true
				m.beginEditTarget()
			case "n", "N", "esc":
				m.confirmSync = false
				m.statusMsg = i18n.T(m.lang, "tui.sync_cancelled", m.opts.platformDisplay())
				m.statusIsError = false
			}
			return m, nil
		}

		// Search input mode
		if m.searching {
			switch key {
			case "enter":
				m.searching = false
			case "esc":
				m.searching = false
				m.searchQuery = ""
				m.cursor = 0
			case "backspace":
				if len(m.searchQuery) > 0 {
					r := []rune(m.searchQuery)
					m.searchQuery = string(r[:len(r)-1])
					m.cursor = 0
				}
			default:
				if len(msg.Runes) > 0 {
					m.searchQuery += string(msg.Runes)
					m.cursor = 0
				}
			}
			return m, nil
		}

		vis := m.visibleEndpoints()
		switch key {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(vis)-1 {
				m.cursor++
			}
		case "0":
			m.filter = filterAll
			m.cursor = 0
		case "1":
			m.filter = filterBreaking
			m.cursor = 0
		case "2":
			m.filter = filterWarning
			m.cursor = 0
		case "3":
			m.filter = filterZombie
			m.cursor = 0
		case "/":
			m.searching = true
		case "l":
			if m.lang == i18n.LangZH {
				m.lang = i18n.LangEN
			} else {
				m.lang = i18n.LangZH
			}
		case "p":
			m.showPatch = !m.showPatch
		case " ":
			if m.cursor >= 0 && m.cursor < len(vis) {
				ed := vis[m.cursor]
				if ed.Severity != diff.SeverityZombie {
					k := endpointKey(ed)
					if m.selected[k] {
						delete(m.selected, k)
					} else {
						m.selected[k] = true
					}
				}
			}
		case "a":
			// Toggle select all syncable visible endpoints
			allSelected := true
			syncable := 0
			for _, ed := range vis {
				if ed.Severity == diff.SeverityZombie {
					continue
				}
				syncable++
				if !m.selected[endpointKey(ed)] {
					allSelected = false
				}
			}
			if syncable > 0 {
				for _, ed := range vis {
					if ed.Severity == diff.SeverityZombie {
						continue
					}
					k := endpointKey(ed)
					if allSelected {
						delete(m.selected, k)
					} else {
						m.selected[k] = true
					}
				}
			}
		case "w":
			keys := m.selectedKeys()
			if len(keys) == 0 {
				m.statusMsg = i18n.T(m.lang, "tui.nothing_selected")
				m.statusIsError = true
				return m, nil
			}
			raw, sum, err := patch.Generate(m.opts.Code, m.opts.Report, patch.Options{
				Format:      "json",
				Endpoints:   keys,
				ExistingDoc: m.opts.Doc,
			})
			if err != nil {
				m.statusMsg = err.Error()
				m.statusIsError = true
				return m, nil
			}
			err = fileutil.CheckOutput(m.opts.ExportPath, m.opts.SpecPath, m.opts.PostmanCollection)
			if err == nil {
				err = fileutil.WriteFile(m.opts.ExportPath, raw)
			}
			if err != nil {
				m.statusMsg = err.Error()
				m.statusIsError = true
				return m, nil
			}
			m.statusMsg = i18n.T(m.lang, "tui.exported", sum.Count, m.opts.ExportPath)
			m.statusIsError = false
		case "m":
			if !m.opts.syncConfigured() {
				m.statusMsg = i18n.T(m.lang, "tui.platform_not_configured", m.opts.platformDisplay())
				m.statusIsError = true
				return m, nil
			}
			m.resumeConfirm = false
			m.beginEditTarget()
		case "s":
			if !m.opts.syncConfigured() {
				m.statusMsg = i18n.T(m.lang, "tui.platform_not_configured", m.opts.platformDisplay())
				m.statusIsError = true
				return m, nil
			}
			keys := m.selectedKeys()
			if len(keys) == 0 {
				m.statusMsg = i18n.T(m.lang, "tui.nothing_selected")
				m.statusIsError = true
				return m, nil
			}
			m.confirmSync = true
			m.statusMsg = m.formatConfirmSyncMsg(len(keys))
			m.statusIsError = false
		}
	}
	return m, nil
}

func (o Options) syncConfigured() bool {
	switch o.effectivePlatform() {
	case "postman":
		if o.PostmanCollection == "" {
			return false
		}
		if postman.IsLocalCollectionPath(o.PostmanCollection, "") {
			return true
		}
		return o.PostmanAPIKey != "" || os.Getenv("POSTMAN_API_KEY") != ""
	case "yapi":
		return o.YApiURL != "" && (o.YApiToken != "" || os.Getenv("YAPI_TOKEN") != "")
	case "apipost":
		return o.ApiPostProject != "" && (o.ApiPostToken != "" || os.Getenv("APIPOST_TOKEN") != "")
	default:
		return o.ApifoxProject != ""
	}
}

func (o Options) syncTargetDesc() string {
	switch o.effectivePlatform() {
	case "postman":
		return firstNonEmpty(o.PostmanTargetFolder, o.PostmanCollection)
	case "yapi":
		return firstNonEmpty(o.YApiCat, o.YApiURL)
	case "apipost":
		return firstNonEmpty(o.ApiPostTargetFolder, o.ApiPostProject)
	default:
		desc := o.ApifoxProject
		if o.ApifoxModuleID > 0 {
			desc += fmt.Sprintf(" (module=%d)", o.ApifoxModuleID)
		}
		if o.ApifoxTargetFolder > 0 {
			desc += fmt.Sprintf(" (folder=%d)", o.ApifoxTargetFolder)
		}
		return desc
	}
}

func (m *Model) applyStringTarget(raw string) {
	val := strings.TrimSpace(raw)
	switch m.opts.effectivePlatform() {
	case "postman":
		m.opts.PostmanTargetFolder = val
	case "yapi":
		m.opts.YApiCat = val
	case "apipost":
		m.opts.ApiPostTargetFolder = val
	}
	if m.resumeConfirm {
		m.resumeConfirm = false
		m.confirmSync = true
		m.statusMsg = m.formatConfirmSyncMsg(len(m.selectedKeys()))
	} else {
		m.statusMsg = i18n.T(m.lang, "tui.target_updated_platform", m.opts.platformDisplay(), val)
	}
	m.statusIsError = false
}

func (o Options) effectivePlatform() string {
	if o.SyncPlatform != "" {
		return o.SyncPlatform
	}
	if o.PostmanCollection != "" {
		return "postman"
	}
	if o.YApiURL != "" {
		return "yapi"
	}
	if o.ApiPostProject != "" {
		return "apipost"
	}
	return "apifox"
}

func (o Options) platformDisplay() string {
	switch o.effectivePlatform() {
	case "postman":
		return "Postman"
	case "yapi":
		return "YApi"
	case "apipost":
		return "ApiPost"
	default:
		return "Apifox"
	}
}

func (m Model) runApifoxSync(keys []string) tea.Cmd {
	return func() tea.Msg {
		raw, sum, err := patch.Generate(m.opts.Code, m.opts.Report, patch.Options{
			Format:      "json",
			Endpoints:   keys,
			ExistingDoc: m.opts.Doc,
		})
		if err != nil {
			return syncResultMsg{err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		switch m.opts.effectivePlatform() {
		case "postman":
			_, err = (&postman.Client{Collection: m.opts.PostmanCollection, APIKey: m.opts.PostmanAPIKey, BaseURL: m.opts.PostmanBaseURL}).Sync(ctx, raw, adapter.SyncOptions{
				TargetFolderPath: m.opts.PostmanTargetFolder,
			})
		case "yapi":
			_, err = (&yapi.Client{BaseURL: m.opts.YApiURL, Token: m.opts.YApiToken, ProjectID: m.opts.YApiProject, Cat: m.opts.YApiCat, Merge: m.opts.YApiMerge}).Sync(ctx, raw, adapter.SyncOptions{
				YApiCat: m.opts.YApiCat, YApiMerge: m.opts.YApiMerge,
			})
		case "apipost":
			_, err = (&apipost.Client{ProjectID: m.opts.ApiPostProject, Token: m.opts.ApiPostToken, BaseURL: m.opts.ApiPostURL}).Sync(ctx, raw, adapter.SyncOptions{
				TargetFolderPath: m.opts.ApiPostTargetFolder,
			})
		default:
			_, err = (&apifox.Client{
				ProjectID: m.opts.ApifoxProject, ModuleID: m.opts.ApifoxModuleID, Token: m.opts.ApifoxToken, BaseURL: m.opts.ApifoxBaseURL,
			}).ImportOpenAPI(ctx, raw, apifox.ImportOptions{
				ModuleID: m.opts.ApifoxModuleID, TargetFolderID: m.opts.ApifoxTargetFolder, DryRun: false,
			})
		}
		if err != nil {
			return syncResultMsg{err: err}
		}
		return syncResultMsg{count: sum.Count}
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func (m Model) View() string {
	var (
		titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#10B981"))
		dimStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8"))
		brStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FB7185"))
		wnStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FBBF24"))
		zmStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#C084FC"))
		okStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#34D399"))
		selBg      = lipgloss.NewStyle().Background(lipgloss.Color("#1E293B")).Bold(true)
		boxStyle   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("#3F3F46")).Padding(0, 1)
	)

	w := m.width
	if w < 60 {
		w = 80
	}
	h := m.height
	if h < 16 {
		h = 24
	}

	// Header
	rep := m.opts.Report
	filterLabel := map[filterMode]string{
		filterAll:      i18n.T(m.lang, "tui.filter_all"),
		filterBreaking: i18n.T(m.lang, "tui.filter_breaking"),
		filterWarning:  i18n.T(m.lang, "tui.filter_warning"),
		filterZombie:   i18n.T(m.lang, "tui.filter_zombie"),
	}[m.filter]
	ver := m.opts.Version
	if ver == "" {
		ver = "dev"
	}
	platformTag := ""
	switch m.opts.effectivePlatform() {
	case "postman":
		if m.opts.PostmanCollection != "" {
			platformTag = fmt.Sprintf("  [Postman:%s]", m.opts.PostmanCollection)
		}
	case "yapi":
		if m.opts.YApiURL != "" {
			platformTag = fmt.Sprintf("  [YApi:%s cat:%s]", m.opts.YApiURL, m.opts.YApiCat)
		}
	case "apipost":
		if m.opts.ApiPostProject != "" {
			platformTag = fmt.Sprintf("  [ApiPost:%s]", m.opts.ApiPostProject)
		}
	default:
		if m.opts.ApifoxProject != "" {
			platformTag = fmt.Sprintf("  [Apifox:%s mod:%d dir:%d]", m.opts.ApifoxProject, m.opts.ApifoxModuleID, m.opts.ApifoxTargetFolder)
		}
	}
	headerLine := fmt.Sprintf("%s %s  %s  [%s]  [%s]%s",
		titleStyle.Render(i18n.T(m.lang, "tui.title")),
		dimStyle.Render(ver),
		i18n.T(m.lang, "tui.stats", rep.CheckedEndpoints, rep.DriftedEndpoints, rep.BreakingCount, rep.WarningCount, rep.ZombieCount),
		filterLabel,
		strings.ToUpper(string(m.lang)),
		dimStyle.Render(platformTag),
	)

	// Two-column pane sizes
	leftW := w*42/100 - 4
	if leftW < 28 {
		leftW = 28
	}
	rightW := w - leftW - 8
	if rightW < 30 {
		rightW = 30
	}
	paneH := h - 7
	if paneH < 8 {
		paneH = 8
	}

	vis := m.visibleEndpoints()
	if m.cursor >= len(vis) && len(vis) > 0 {
		m.cursor = len(vis) - 1
	}

	// Left pane: endpoints list
	var leftLines []string
	leftTitle := titleStyle.Render(i18n.T(m.lang, "tui.endpoints", len(vis), len(m.selectedKeys())))
	leftLines = append(leftLines, leftTitle)
	if m.searching || m.searchQuery != "" {
		leftLines = append(leftLines, dimStyle.Render(i18n.T(m.lang, "tui.search_prompt")+m.searchQuery))
	}
	leftLines = append(leftLines, "")

	if len(vis) == 0 {
		leftLines = append(leftLines, dimStyle.Render(i18n.T(m.lang, "tui.no_endpoints")))
	} else {
		maxRows := paneH - 3
		if maxRows < 3 {
			maxRows = 3
		}
		start := 0
		if m.cursor >= maxRows {
			start = m.cursor - maxRows + 1
		}
		end := start + maxRows
		if end > len(vis) {
			end = len(vis)
		}
		for i := start; i < end; i++ {
			ed := vis[i]
			badge := wnStyle.Render("WARN")
			switch ed.Severity {
			case diff.SeverityBreaking:
				badge = brStyle.Render("BRK ")
			case diff.SeverityZombie:
				badge = zmStyle.Render("ZMB ")
			}
			check := "[ ]"
			if ed.Severity == diff.SeverityZombie {
				check = " - "
			} else if m.selected[endpointKey(ed)] {
				check = okStyle.Render("[x]")
			}
			pointer := " "
			if i == m.cursor {
				pointer = "❯"
			}
			label := fmt.Sprintf("%s %s %s %s %s", pointer, check, badge, ed.Method, ed.Path)
			if i == m.cursor {
				label = selBg.Render(label)
			}
			leftLines = append(leftLines, label)
		}
	}

	// Right pane: details or patch preview
	var rightLines []string
	if m.showPatch {
		rightLines = append(rightLines, titleStyle.Render(i18n.T(m.lang, "tui.patch_preview")), "")
		keys := m.selectedKeys()
		if len(keys) == 0 {
			rightLines = append(rightLines, dimStyle.Render(i18n.T(m.lang, "tui.no_selection_patch")))
		} else {
			raw, _, err := patch.Generate(m.opts.Code, m.opts.Report, patch.Options{
				Format:      "json",
				Endpoints:   keys,
				ExistingDoc: m.opts.Doc,
			})
			if err != nil {
				rightLines = append(rightLines, brStyle.Render(err.Error()))
			} else {
				lines := strings.Split(string(raw), "\n")
				maxLines := paneH - 3
				if len(lines) > maxLines {
					lines = append(lines[:maxLines-1], dimStyle.Render("... (truncated, press 'w' to export full JSON)"))
				}
				rightLines = append(rightLines, lines...)
			}
		}
	} else {
		rightLines = append(rightLines, titleStyle.Render(i18n.T(m.lang, "tui.details")), "")
		if len(vis) == 0 || m.cursor < 0 || m.cursor >= len(vis) {
			rightLines = append(rightLines, dimStyle.Render(i18n.T(m.lang, "tui.no_endpoints")))
		} else {
			ed := vis[m.cursor]
			sevRender := wnStyle.Render(string(ed.Severity))
			if ed.Severity == diff.SeverityBreaking {
				sevRender = brStyle.Render(string(ed.Severity))
			} else if ed.Severity == diff.SeverityZombie {
				sevRender = zmStyle.Render(string(ed.Severity))
			}
			rightLines = append(rightLines, fmt.Sprintf("[%s] %s %s", sevRender, ed.Method, ed.Path), "")
			for _, it := range ed.Items {
				rightLines = append(rightLines, "  "+reporter.FormatItemLocalized(it, m.lang))
			}
		}
	}

	leftPane := boxStyle.Width(leftW).Height(paneH).Render(strings.Join(leftLines, "\n"))
	rightPane := boxStyle.Width(rightW).Height(paneH).Render(strings.Join(rightLines, "\n"))
	body := lipgloss.JoinHorizontal(lipgloss.Top, leftPane, " ", rightPane)

	// Footer status + help
	statusLine := ""
	if m.syncing {
		statusLine = okStyle.Render(m.renderSyncProgress())
	} else if m.editTargetStep == 1 {
		statusLine = wnStyle.Render(i18n.T(m.lang, "tui.edit_module_prompt") + m.editInput + "█")
	} else if m.editTargetStep == 2 {
		statusLine = wnStyle.Render(i18n.T(m.lang, "tui.edit_folder_prompt") + m.editInput + "█")
	} else if m.editTargetStep == 3 {
		statusLine = wnStyle.Render(i18n.T(m.lang, "tui.edit_folder_prompt_platform", m.opts.platformDisplay()) + m.editInput + "█")
	} else if m.statusMsg != "" {
		if m.statusIsError {
			statusLine = brStyle.Render(m.statusMsg)
		} else {
			statusLine = okStyle.Render(m.statusMsg)
		}
	}
	helpLine := dimStyle.Render(i18n.T(m.lang, "tui.help_bar"))

	var out []string
	out = append(out, headerLine, body)
	if statusLine != "" {
		out = append(out, statusLine)
	}
	out = append(out, helpLine)
	return strings.Join(out, "\n")
}

func syncTickCmd() tea.Cmd {
	return tea.Tick(80*time.Millisecond, func(t time.Time) tea.Msg {
		return syncTickMsg(t)
	})
}

func (m *Model) beginEditTarget() {
	if m.opts.effectivePlatform() != "apifox" {
		m.editTargetStep = 3
		m.editInput = m.opts.editTargetInitial()
		m.statusMsg = i18n.T(m.lang, "tui.edit_folder_prompt_platform", m.opts.platformDisplay())
		m.statusIsError = false
		return
	}
	m.editTargetStep = 1
	if m.opts.ApifoxModuleID > 0 {
		m.editInput = strconv.Itoa(m.opts.ApifoxModuleID)
	} else {
		m.editInput = ""
	}
	m.statusMsg = ""
	m.statusIsError = false
}

func (o Options) editTargetInitial() string {
	switch o.effectivePlatform() {
	case "postman":
		return o.PostmanTargetFolder
	case "yapi":
		return o.YApiCat
	case "apipost":
		return o.ApiPostTargetFolder
	default:
		return ""
	}
}

func (m Model) formatConfirmSyncMsg(count int) string {
	return i18n.T(m.lang, "tui.confirm_sync", count, m.opts.platformDisplay(), m.opts.syncTargetDesc())
}

func (m Model) renderSyncProgress() string {
	spin := tuiSpinFrames[m.syncFrame%len(tuiSpinFrames)]
	const width = 12
	pos := m.syncFrame % width
	var bar strings.Builder
	for i := 0; i < width; i++ {
		if i == pos || i == (pos+1)%width || i == (pos+2)%width {
			bar.WriteRune('█')
		} else {
			bar.WriteRune('░')
		}
	}
	elapsed := time.Since(m.syncStarted).Seconds()
	return fmt.Sprintf("%s [%s] %s (%.1fs)", spin, bar.String(), i18n.T(m.lang, "tui.syncing", m.syncCount, m.opts.platformDisplay()), elapsed)
}
