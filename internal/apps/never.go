package apps

// The apps the AI never gets, whatever the user answers. A terminal, or a
// program with one in it, would let it run anything on this computer, outside
// the sandbox its own commands run in. Password managers and Windows' security
// settings guard everything else. And in OpenClose it could give itself the
// permissions it is meant to ask for.

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	aTerminal = "a program that can run commands"
	aSecret   = "where passwords and keys are kept"
	aControl  = "part of the computer's own controls"
	aSelf     = "the app the AI itself runs in"
	aRemote   = "a way into other computers"
	anEditor  = "a program with a terminal in it"
)

// neverFiles are program files, without .exe.
var neverFiles = map[string]string{}

func init() {
	for why, names := range map[string]string{
		aTerminal: `cmd powershell pwsh powershell_ise windowsterminal windowsterminalpreview wt conhost openconsole bash sh zsh mintty git-bash git-cmd wsl wslg wslhost
			ubuntu debian alacritty wezterm wezterm-gui hyper tabby conemu conemu64 conemuc64 cmder warp ghostty rio termius mobaxterm nu fish xterm
			wscript cscript mshta rundll32 regsvr32 python pythonw py pyw node deno bun ruby irb perl php java lua rterm rgui rstudio jupyter-lab jupyterlab
			docker docker\ desktop msys2 mingw64 ucrt64 clang64 explorer totalcmd totalcmd64 doublecmd files filesapp`,
		aSecret: `1password bitwarden keepass keepassxc lastpass dashlane nordpass roboform enpass proton\ pass protonpass keeper keeperpasswordmanager
			credwiz credentialuibroker certmgr passwordsafe pwsafe buttercup authy authy\ desktop yubioath-desktop yubico\ authenticator authenticator kleopatra
			veracrypt secrets\ manager icloudpasswords`,
		aControl: `systemsettings systemsettingsadminflows control controlpanel regedit regedt32 taskmgr mmc msconfig consent sechealthui securityhealthhost securityhealthsystray
			useraccountcontrolsettings lusrmgr gpedit secpol dllhost logonui lockapp winlogon shellexperiencehost startmenuexperiencehost searchhost searchapp
			shellhost textinputhost procexp procexp64 processhacker systeminformer autoruns autoruns64 msiexec taskschd services winver optionalfeatures
			resmon perfmon msinfo32 osk tabtip pad.console.host`,
		aSelf:   `openclose`,
		aRemote: `mstsc msrdc msrdcw teamviewer anydesk rustdesk parsecd putty kitty puttytel plink winscp securecrt xshell vncviewer remotedesktop quickassist`,
		anEditor: `code code\ -\ insiders vscodium codium cursor windsurf kiro trae zed devenv idea64 idea pycharm64 pycharm webstorm64 goland64 clion64 rider64
			phpstorm64 rubymine64 rustrover64 datagrip64 dataspell64 fleet studio64 eclipse netbeans64 positron claude codex chatgpt opencode antigravity codelite gitkraken`,
	} {
		for _, n := range strings.Fields(strings.ReplaceAll(names, `\ `, "\x00")) {
			neverFiles[strings.ReplaceAll(n, "\x00", " ")] = why
		}
	}
}

// neverNames are words in the names of apps and of their packages, for those
// that come under many file names.
var neverNames = []struct{ word, why string }{
	{"windows terminal", aTerminal}, {"windowsterminal", aTerminal}, {"command prompt", aTerminal}, {"powershell", aTerminal}, {"terminal", aTerminal},
	{"python 3", aTerminal}, {"idle (python", aTerminal}, {"git gui", aTerminal}, {"power automate", aTerminal}, {"powerautomate", aTerminal}, {"file explorer", aTerminal}, {"windows explorer", aTerminal}, {"git bash", aTerminal},
	{"password", aSecret}, {"bitwarden", aSecret}, {"keepass", aSecret}, {"authenticator", aSecret}, {"credential", aSecret},
	{"registry editor", aControl}, {"task manager", aControl}, {"windows security", aControl}, {"immersivecontrolpanel", aControl},
	{"sechealthui", aControl}, {"windows tools", aControl}, {"administrative tools", aControl}, {"uninstall", aControl}, {"run dialog", aControl},
	{"remote desktop", aRemote}, {"quick assist", aRemote}, {"on-screen keyboard", aControl}, {"visual studio", anEditor}, {"openclose", aSelf},
}

// neverClasses are windows that are a terminal or the desktop itself, whatever
// program shows them.
var neverClasses = map[string]string{
	"ConsoleWindowClass": aTerminal, "CASCADIA_HOSTING_WINDOW_CLASS": aTerminal, "PseudoConsoleWindow": aTerminal, "mintty": aTerminal,
	"CabinetWClass": aTerminal, "ExploreWClass": aTerminal, "Progman": aControl, "WorkerW": aControl, "Shell_TrayWnd": aControl, "Shell_SecondaryTrayWnd": aControl,
	"Credential Dialog Xaml Host": aSecret,
}

var browsers = map[string]bool{"chrome": true, "msedge": true, "firefox": true, "brave": true, "opera": true, "vivaldi": true, "arc": true, "chromium": true,
	"librewolf": true, "waterfox": true, "zen": true, "thorium": true, "duckduckgo": true}

func browserName(name string) bool {
	for w := range strings.FieldsSeq(strings.ToLower(name)) {
		if browsers[w] || w == "edge" {
			return true
		}
	}
	return false
}

// base is a program's file name without its folder and ending.
func base(exe string) string {
	exe = strings.ToLower(exe[strings.LastIndexAny(exe, `\/`)+1:])
	return strings.TrimSuffix(exe, ".exe")
}

// never says why the AI may not have an app, or "" when it may.
func never(name, exe, class, title string) string {
	if exe != "" {
		if self, err := os.Executable(); err == nil && strings.EqualFold(filepath.Clean(self), filepath.Clean(exe)) {
			return aSelf
		}
		if why := neverFiles[base(exe)]; why != "" {
			return why
		}
	}
	if why := neverClasses[class]; why != "" {
		return why
	}
	low := strings.ToLower(strings.TrimSpace(name))
	if low == "control panel" {
		return aControl
	}
	if why := neverFiles[strings.TrimSuffix(low, ".exe")]; why != "" {
		return why
	}
	for _, n := range neverNames {
		if strings.Contains(low, n.word) {
			return n.why
		}
	}
	// A browser's own page of saved passwords.
	if t := strings.ToLower(title); strings.HasPrefix(t, "password manager") || strings.HasPrefix(t, "passwords - ") || strings.Contains(t, "saved passwords") {
		return aSecret
	}
	return ""
}

// neverID looks at what a Start menu entry starts. Only programs and apps from
// the Store may be started: a script or a web address may not.
func neverID(id, target string) string {
	low := strings.ToLower(id)
	for _, n := range neverNames {
		if strings.Contains(low, strings.ReplaceAll(n.word, " ", "")) {
			return n.why
		}
	}
	// Windows' own entries have names such as Microsoft.Windows.Explorer.
	if why := neverFiles[low[strings.LastIndexByte(low, '.')+1:]]; why != "" {
		return why
	}
	if why := neverFiles[base(id)]; why != "" {
		return why
	}
	if strings.HasPrefix(low, "steam://rungameid/") {
		return "" // a game
	}
	if strings.Contains(low, "://") {
		return "a link, not an app"
	}
	if ext := strings.ToLower(filepath.Ext(target)); target != "" && ext != ".exe" {
		return "not an app"
	}
	return ""
}

// hidden leaves out windows the AI isn't even told about: OpenClose's own, and
// REAPER's reminder that it is being evaluated, which is for the user to
// answer.
func hidden(w window) bool {
	if never(w.app.Name, w.exe, w.class, "") == aSelf {
		return true
	}
	return base(w.exe) == "reaper" && strings.HasPrefix(w.title, "About REAPER")
}
