// Package store saves chats, settings and the file library as plain JSON in
// the user's data folder.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"openclose/internal/paths"
)

func NewID() string {
	b := make([]byte, 9)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

type File struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	Kind     string    `json:"kind"` // image, document, sheet, other
	Mime     string    `json:"mime"`
	Size     int64     `json:"size"`
	Created  time.Time `json:"created"`
	ChatID   string    `json:"chatId,omitempty"`
	Origin   string    `json:"origin"` // uploaded, created, or found on this computer by the AI
	Preview  string    `json:"preview,omitempty"`
	Sheets   int       `json:"sheets,omitempty"`
	Rows     int       `json:"rows,omitempty"`
	SourceID string    `json:"sourceId,omitempty"` // for edited copies
}

type Source struct {
	N       int    `json:"n"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Site    string `json:"site"`
	Snippet string `json:"snippet"`
}

type Stats struct {
	Tokens       int     `json:"tokens"`
	TokensPerSec float64 `json:"tokensPerSec"`
	Seconds      float64 `json:"seconds"`
}

// Change is one file the AI created, edited or removed in a project copy,
// kept so the chat can show exactly what happened. Diff holds unified-diff
// hunks ("@@ -1,3 +1,4 @@" headers, then lines starting with " ", "-" or "+").
type Change struct {
	Path    string `json:"path"`
	Kind    string `json:"kind"`           // create, edit, delete or move
	From    string `json:"from,omitempty"` // where a moved file was
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Diff    string `json:"diff,omitempty"`
	Clipped bool   `json:"clipped,omitempty"`
	// Size is set for a file shown by its size, not line by line, such as a
	// built program.
	Size int64 `json:"size,omitempty"` // Diff stops early; the counts still cover everything
}

type Action struct {
	Change *Change `json:"change,omitempty"`
	// Changes are the files one call saved into the project.
	Changes []Change `json:"changes,omitempty"`
	Detail  string   `json:"detail,omitempty"`
	Label   string   `json:"label"`
	Result  string   `json:"result"`
	Shot    *Shot    `json:"shot,omitempty"`
	// Tool and Args are the call the AI made, with long text in the
	// arguments shortened, so later replies can be shown it as a real call.
	Tool string `json:"tool,omitempty"`
	Args string `json:"args,omitempty"`
	// At is how many characters (Unicode code points) of the reply's text
	// came before this action. A screenshot sent while working appears there
	// in the reply; older replies have no At.
	At int `json:"at,omitempty"`
}

// Shot is a screenshot the AI sent the user, shown in its reply. The picture
// is a library file, so Delete my data removes it with the rest.
type Shot struct {
	File    string `json:"file"` // the library file's ID
	Caption string `json:"caption,omitempty"`
	Name    string `json:"name,omitempty"`
	Page    string `json:"page,omitempty"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
}

type Message struct {
	Actions     []Action `json:"actions,omitempty"`
	ID          string   `json:"id"`
	Role        string   `json:"role"` // user, assistant
	Content     string   `json:"content"`
	Thinking    string   `json:"thinking,omitempty"`
	ThinkingSec float64  `json:"thinkingSec,omitempty"`
	Attachments []File   `json:"attachments,omitempty"`
	Files       []File   `json:"files,omitempty"` // files the assistant created
	Sources     []Source `json:"sources,omitempty"`
	WebSearch   bool     `json:"webSearch,omitempty"`
	SearchQuery string   `json:"searchQuery,omitempty"` // older chats: the one search the app ran
	// What was searched for while answering this message (the model writes
	// these itself when it can use the web search tool).
	SearchQueries []string  `json:"searchQueries,omitempty"`
	Stats         *Stats    `json:"stats,omitempty"`
	Error         string    `json:"error,omitempty"`
	ModelID       string    `json:"modelId,omitempty"`
	Created       time.Time `json:"created"`
	Compacted     bool      `json:"compacted,omitempty"` // covered by the summary
	Notice        string    `json:"notice,omitempty"`    // plain-language note shown under a reply
	// Skills are the names of the skills the user chose for this message, or
	// that this reply used.
	Skills []string `json:"skills,omitempty"`
	// Auto is a message the app wrote to go on with a goal (chat/goals.go). It
	// is never taken for the user's own words.
	Auto bool `json:"auto,omitempty"`
}

type Chat struct {
	Coding      bool      `json:"coding,omitempty"`
	Agent       bool      `json:"agent,omitempty"`
	Folders     []string  `json:"folders,omitempty"`
	Compactions int       `json:"compactions,omitempty"`
	LastLimit   int       `json:"lastLimit,omitempty"`
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Created     time.Time `json:"created"`
	Updated     time.Time `json:"updated"`
	Pinned      bool      `json:"pinned"`
	ModelID     string    `json:"modelId"`
	Messages    []Message `json:"messages"`
	Summary     string    `json:"summary,omitempty"` // compacted earlier conversation
	ActiveSheet string    `json:"activeSheet,omitempty"`
	SheetMode   bool      `json:"sheetMode,omitempty"`
	LastTokens  int       `json:"lastTokens,omitempty"`
	// MemoryIDs are the memories the AI had saved when this chat began, which
	// are the ones it uses (see LearnedIDs). Null in chats from before that.
	MemoryIDs []string `json:"memoryIds"`
	// SkillList is the list of skills this chat began with, SkillsAt is the
	// message that told of a later one, if any, and SkillsSum stands for what
	// that one said (see chat/skills.go).
	SkillList string `json:"skillList,omitempty"`
	SkillsAt  string `json:"skillsAt,omitempty"`
	SkillsSum string `json:"skillsSum,omitempty"`
	// Day is the date the start of the prompt gives, and DayAt the message that
	// told of a later one, DayTold, if any (see chat/prompt.go).
	Day     string `json:"day,omitempty"`
	DayAt   string `json:"dayAt,omitempty"`
	DayTold string `json:"dayTold,omitempty"`
	// CanSearch says that this coding chat's tools include web search. It stays
	// listed when the user switches that off, and then only says so.
	CanSearch bool `json:"canSearch,omitempty"`
	// Effort is how hard the AI thinks in this chat. A new chat starts with
	// the one its first message was sent with, and then only SetEffort
	// changes it.
	Effort string `json:"effort,omitempty"`
}

type ChatSummary struct {
	Coding  bool      `json:"coding,omitempty"`
	Agent   bool      `json:"agent,omitempty"`
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Updated time.Time `json:"updated"`
	Pinned  bool      `json:"pinned"`
	Preview string    `json:"preview"`
	Folder  string    `json:"folder,omitempty"` // the chat folder it is filed in
	Effort  string    `json:"effort,omitempty"`
}

// ModelOptions are the advanced settings saved for one model. 0 or nothing
// means Auto. KeyBits and ValueBits set the precision of the conversation
// memory's two halves separately: 4, 8, 16 or 32.
type ModelOptions struct {
	Context      int    `json:"context"`
	KeyBits      int    `json:"keyBits"`
	ValueBits    int    `json:"valueBits"`
	Threads      int    `json:"threads,omitempty"`      // while writing
	BatchThreads int    `json:"batchThreads,omitempty"` // while reading
	Batch        int    `json:"batch,omitempty"`        // tokens read at a time
	CacheMB      int    `json:"cacheMB,omitempty"`      // memory for earlier conversations; -1 is none
	GPU          string `json:"gpu,omitempty"`          // "on" or "off"
	MTP          string `json:"mtp,omitempty"`          // "off" writes one word at a time
	IdleMinutes  int    `json:"idleMinutes,omitempty"`  // unload after this long without use; -1 is never
	Engine       string `json:"engine,omitempty"`       // "llama" or "strata"
	// CacheBits is the older single setting for both halves. It is only read
	// from existing settings files and moved into KeyBits and ValueBits.
	CacheBits int `json:"cacheBits,omitempty"`
}

// upgradeModelOptions moves the older shared cache setting into the separate
// key and value settings.
func upgradeModelOptions(m map[string]ModelOptions) {
	for id, o := range m {
		if o.CacheBits != 0 && o.KeyBits == 0 && o.ValueBits == 0 {
			o.KeyBits, o.ValueBits = o.CacheBits, o.CacheBits
		}
		o.CacheBits = 0
		m[id] = o
	}
}

type Settings struct {
	Models map[string]ModelOptions `json:"modelOptions,omitempty"`
	// Memories is the older single list. It is only read from existing
	// settings files and moved into the chat and coding lists (memory.go).
	Memories        []string `json:"memories,omitempty"`
	SandboxImage    string   `json:"sandboxImage,omitempty"`
	NoWebLibraries  bool     `json:"noWebLibraries,omitempty"` // pages the AI tests may not load code libraries from the internet
	DefaultModel    string   `json:"defaultModel"`
	WebSearch       bool     `json:"webSearch"`
	Name            string   `json:"name"`
	AboutMe         string   `json:"aboutMe"`
	SearchURL       string   `json:"searchUrl,omitempty"`
	ShowThinking    bool     `json:"showThinking"`
	SystemPromptOff bool     `json:"systemPromptOff"`
	OnboardingDone  bool     `json:"onboardingDone"`
	// NoPackageDownloads keeps the commands the AI runs from downloading
	// packages and tools from package sites.
	NoPackageDownloads bool `json:"noPackageDownloads,omitempty"`
	// PluginTesting lets the AI load the audio plugins it builds in REAPER.
	// It is off until the user turns it on, so other chats aren't given tools
	// they won't use.
	PluginTesting bool `json:"pluginTesting,omitempty"`
	// AndroidTesting lets the AI build Android apps and try them on an
	// emulator. It is off until the user turns it on, for the same reason.
	AndroidTesting bool `json:"androidTesting,omitempty"`
	// AppControl lets the AI use the apps on this computer, each once the user
	// has allowed it in that chat. It is off until the user turns it on here:
	// neither the AI nor the phone can.
	AppControl bool `json:"appControl,omitempty"`
	// RemoteModels lets chats use AI models that run on a server of the user's
	// own or at an online service, which then get what is in the chat. It is
	// off until the user turns it on here: neither the AI nor the phone can.
	RemoteModels bool `json:"remoteModels,omitempty"`
	// NoAutoMemory stops the AI saving things to the chat memory by itself.
	NoAutoMemory bool `json:"noAutoMemory,omitempty"`
	// NoAutoSkills stops the AI writing and changing skills by itself.
	NoAutoSkills bool `json:"noAutoSkills,omitempty"`
	// NoCodingSearch keeps the AI from searching the web while it codes.
	NoCodingSearch bool `json:"noCodingSearch,omitempty"`
	// CodingSteps is how many steps a coding reply may take. 0 is the app's own
	// limit, and -1 is none.
	CodingSteps int `json:"codingSteps,omitempty"`
	// NoAgentSearch keeps the AI from searching the web in agent mode.
	NoAgentSearch bool `json:"noAgentSearch,omitempty"`
	// MailContacts lets the AI email people in the contacts without asking.
	// It is off until the user turns it on.
	MailContacts bool `json:"mailContacts,omitempty"`
	// Theme is "light", or empty for the dark look.
	Theme string `json:"theme,omitempty"`
	// PhoneScreen lets the paired phone see this computer's screen.
	PhoneScreen bool `json:"phoneScreen,omitempty"`
	// PhoneControl lets it use the mouse and keyboard too, while it is looking.
	PhoneControl bool `json:"phoneControl,omitempty"`
	// PhoneCommands lets the paired phone run commands from coding replies.
	// It is off until the user turns it on here: neither the AI nor the phone can.
	PhoneCommands bool `json:"phoneCommands,omitempty"`
	// NoPhonePages keeps the paired phone from opening the web pages of projects.
	// Only the user can change it, here.
	NoPhonePages bool `json:"noPhonePages,omitempty"`
	// NoUpdateCheck stops the daily look for a newer version of OpenClose.
	NoUpdateCheck bool `json:"noUpdateCheck,omitempty"`
}

type Store struct {
	mu       sync.Mutex
	index    map[string]ChatSummary
	settings Settings
	library  []File
	folders  chatFolders
	memory   memoryFile
	skills   skillFile
	contacts []Contact
	goals    map[string]Goal
	ran      ranCommands
}

func Open() *Store {
	s := &Store{index: map[string]ChatSummary{}}
	s.settings = Settings{ShowThinking: true}
	if b, err := os.ReadFile(paths.SettingsFile()); err == nil {
		_ = json.Unmarshal(b, &s.settings)
		upgradeModelOptions(s.settings.Models)
	}
	if b, err := os.ReadFile(s.libraryFile()); err == nil {
		_ = json.Unmarshal(b, &s.library)
	}
	if b, err := os.ReadFile(s.indexFile()); err == nil {
		var list []ChatSummary
		if json.Unmarshal(b, &list) == nil {
			for _, c := range list {
				s.index[c.ID] = c
			}
		}
	} else {
		s.rebuildIndex()
	}
	s.loadFolders()
	s.loadMemory()
	s.loadSkills()
	s.loadContacts()
	s.loadGoals()
	s.loadRan()
	return s
}

// ContextDir holds the exact text sent to the model with each user message,
// so conversations can be replayed word-for-word (which lets the engine reuse
// its cache instead of re-reading the whole chat every turn).
func ContextDir(chatID string) string {
	return filepath.Join(paths.ChatsDir(), chatID+".ctx")
}

func (s *Store) indexFile() string   { return filepath.Join(paths.ChatsDir(), "index.json") }
func (s *Store) libraryFile() string { return filepath.Join(paths.DataDir(), "library.json") }
func (s *Store) chatFile(id string) string {
	return filepath.Join(paths.ChatsDir(), id+".json")
}

// notChats are the files in the chats folder that aren't a chat.
var notChats = []string{"index.json", "folders.json", "memory.json", "ran.json", "skills.json", "contacts.json", "goals.json", "gmail.json"}

func (s *Store) rebuildIndex() {
	entries, _ := os.ReadDir(paths.ChatsDir())
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") || slices.Contains(notChats, e.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(paths.ChatsDir(), e.Name()))
		if err != nil {
			continue
		}
		var c Chat
		if json.Unmarshal(b, &c) == nil && c.ID != "" {
			s.index[c.ID] = summarize(c)
		}
	}
	s.saveIndexLocked()
}

func summarize(c Chat) ChatSummary {
	preview := ""
	for i := len(c.Messages) - 1; i >= 0; i-- {
		if c.Messages[i].Content != "" {
			preview = c.Messages[i].Content
			break
		}
	}
	preview = strings.Join(strings.Fields(preview), " ")
	if len([]rune(preview)) > 90 {
		preview = string([]rune(preview)[:90]) + "…"
	}
	return ChatSummary{Coding: c.Coding, Agent: c.Agent, ID: c.ID, Title: c.Title, Updated: c.Updated, Pinned: c.Pinned, Preview: preview, Effort: c.Effort}
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Store) saveIndexLocked() {
	list := make([]ChatSummary, 0, len(s.index))
	for _, c := range s.index {
		list = append(list, c)
	}
	_ = writeJSON(s.indexFile(), list)
}

// ListChats returns chats, newest first, pinned on top.
func (s *Store) ListChats() []ChatSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := make([]ChatSummary, 0, len(s.index))
	for _, c := range s.index {
		c.Folder = s.folderOfLocked(c)
		list = append(list, c)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Pinned != list[j].Pinned {
			return list[i].Pinned
		}
		return list[i].Updated.After(list[j].Updated)
	})
	return list
}

func (s *Store) GetChat(id string) (Chat, error) {
	b, err := os.ReadFile(s.chatFile(id))
	if err != nil {
		return Chat{}, err
	}
	var c Chat
	err = json.Unmarshal(b, &c)
	return c, err
}

func (s *Store) SaveChat(c Chat) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// A reply saves the chat it read when it began. The user may have chosen
	// another thinking level since.
	if e := s.index[c.ID].Effort; e != "" {
		c.Effort = e
	}
	return s.saveChatLocked(c)
}

func (s *Store) saveChatLocked(c Chat) error {
	if err := writeJSON(s.chatFile(c.ID), c); err != nil {
		return err
	}
	s.index[c.ID] = summarize(c)
	s.saveIndexLocked()
	return nil
}

// SetEffort changes how hard the AI thinks in a chat.
func (s *Store) SetEffort(id, effort string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.GetChat(id)
	if err != nil {
		return err
	}
	c.Effort = effort
	return s.saveChatLocked(c)
}

// Effort is how hard the AI thinks in a chat, or "" when that was never set.
func (s *Store) Effort(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.index[id].Effort
}

func (s *Store) DeleteChat(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.index, id)
	s.saveIndexLocked()
	if _, ok := s.folders.Chats[id]; ok {
		delete(s.folders.Chats, id)
		_ = s.saveFoldersLocked()
	}
	s.forgetChatLocked(id)
	s.forgetRanLocked(id)
	s.dropGoalLocked(id)
	_ = os.RemoveAll(ContextDir(id))
	return os.Remove(s.chatFile(id))
}

// HasChat reports whether there is a chat with this ID.
func (s *Store) HasChat(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.index[id]
	return ok
}

// SearchChats finds chats whose title or messages contain the query.
func (s *Store) SearchChats(q string) []ChatSummary {
	q = strings.ToLower(strings.TrimSpace(q))
	all := s.ListChats()
	if q == "" {
		return all
	}
	var out []ChatSummary
	for _, c := range all {
		if strings.Contains(strings.ToLower(c.Title), q) {
			out = append(out, c)
			continue
		}
		b, err := os.ReadFile(s.chatFile(c.ID))
		if err == nil && strings.Contains(strings.ToLower(string(b)), q) {
			out = append(out, c)
		}
	}
	return out
}

func (s *Store) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings
}

func (s *Store) SaveSettings(st Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings = st
	return writeJSON(paths.SettingsFile(), st)
}

func (s *Store) UpdateSettings(f func(*Settings)) Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.settings)
	_ = writeJSON(paths.SettingsFile(), s.settings)
	return s.settings
}

// Library ---------------------------------------------------------------

func (s *Store) AddFile(f File) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.library = append(s.library, f)
	_ = writeJSON(s.libraryFile(), s.library)
}

func (s *Store) UpdateFile(f File) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.library {
		if s.library[i].ID == f.ID {
			s.library[i] = f
		}
	}
	_ = writeJSON(s.libraryFile(), s.library)
}

func (s *Store) Library() []File {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]File, 0, len(s.library))
	for i := len(s.library) - 1; i >= 0; i-- {
		if _, err := os.Stat(s.library[i].Path); err == nil {
			out = append(out, s.library[i])
		}
	}
	return out
}

func (s *Store) GetFile(id string) (File, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.library {
		if f.ID == id {
			return f, true
		}
	}
	return File{}, false
}

func (s *Store) DeleteFile(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, f := range s.library {
		if f.ID == id {
			s.library = append(s.library[:i], s.library[i+1:]...)
			_ = writeJSON(s.libraryFile(), s.library)
			if strings.HasPrefix(filepath.Clean(f.Path), filepath.Clean(paths.FilesDir())) {
				return os.Remove(f.Path)
			}
			return nil
		}
	}
	return nil
}

// Wiping -----------------------------------------------------------------

// Usage describes what Wipe would delete.
type Usage struct {
	Chats int   `json:"chats"`
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

// wipeDirs are the folders that hold personal data: in the data folder, and
// where coding mode runs projects. The models folder is deliberately not here.
func wipeDirs() []string {
	return []string{paths.ChatsDir(), paths.FilesDir(), paths.LogsDir(), paths.RunsDir()}
}

// Usage counts the chats and files, and the disk space, a wipe would free.
func (s *Store) Usage() Usage {
	s.mu.Lock()
	u := Usage{Chats: len(s.index)}
	u.Bytes += int64(len(s.settings.Name) + len(s.settings.AboutMe) + len(s.settings.SandboxImage))
	for _, f := range s.library {
		if _, err := os.Stat(f.Path); err == nil {
			u.Files++
		}
	}
	s.mu.Unlock()
	for _, d := range wipeDirs() {
		_ = filepath.WalkDir(d, func(_ string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				if info, err := e.Info(); err == nil {
					u.Bytes += info.Size()
				}
			}
			return nil
		})
	}
	return u
}

// Wipe permanently deletes every chat, library file, log and the personal
// details saved in settings. AI models and the app's other settings are kept.
// Stop anything that is writing to those folders first (a running chat, the
// engine and search logs), or Windows will refuse to delete open files.
func (s *Store) Wipe() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	for _, d := range wipeDirs() {
		if err := clearDir(d); err != nil {
			errs = append(errs, err)
		}
	}
	for _, f := range []string{s.libraryFile()} {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	s.index = map[string]ChatSummary{}
	s.folders = chatFolders{Chats: map[string]string{}}
	s.library = nil
	s.memory = memoryFile{}
	s.skills = skillFile{}
	s.contacts, s.goals = nil, nil
	s.ran = nil
	s.settings.Name, s.settings.AboutMe = "", ""
	s.settings.MailContacts = false
	s.settings.Memories, s.settings.SandboxImage = nil, ""
	if err := writeJSON(paths.SettingsFile(), s.settings); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// clearDir deletes everything inside dir but keeps dir itself. A file that is
// briefly locked (antivirus, a search indexer) gets a few more tries.
func clearDir(dir string) error {
	var last error
	for try := 0; try < 4; try++ {
		last = nil
		entries, err := os.ReadDir(dir)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		for _, e := range entries {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				last = err
			}
		}
		if last == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return last
}

// ChatFolder is a folder the user files chats in, to keep them together.
// Chat mode and Coding mode have folders of their own: a folder holds only
// chats of its mode and is shown only in that mode.
type ChatFolder struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Coding  bool      `json:"coding,omitempty"` // a folder for Coding mode chats
	Agent   bool      `json:"agent,omitempty"`  // or for Agent mode ones
	Created time.Time `json:"created"`
}

// chatFolders is the folders and which chat is filed in each. It is kept
// apart from the chats themselves, so filing a chat never races with a reply
// that is being saved.
type chatFolders struct {
	Folders []ChatFolder      `json:"folders"`
	Chats   map[string]string `json:"chats"` // chat ID → folder ID
}

func (s *Store) foldersFile() string { return filepath.Join(paths.ChatsDir(), "folders.json") }

func (s *Store) loadFolders() {
	s.folders = chatFolders{}
	if b, err := os.ReadFile(s.foldersFile()); err == nil {
		_ = json.Unmarshal(b, &s.folders)
	}
	if s.folders.Chats == nil {
		s.folders.Chats = map[string]string{}
	}
	if s.separateFoldersLocked() {
		_ = s.saveFoldersLocked()
	}
}

// separateFoldersLocked gives each mode folders of its own. Folders made
// before modes had their own could hold chats of both. A folder whose chats
// are all of the other mode moves to that mode. A folder holding both keeps
// the chats of its own mode, and the others go to a new folder of the same
// name in their mode, so no chat loses its place. It reports whether anything
// changed.
func (s *Store) separateFoldersLocked() bool {
	coding, chat := map[string]bool{}, map[string]bool{}
	for chatID, folder := range s.folders.Chats {
		if c, ok := s.index[chatID]; ok && c.Coding {
			coding[folder] = true
		} else if ok && !c.Agent { // agent chats came after modes had their own
			chat[folder] = true
		}
	}
	changed := false
	var twins []ChatFolder
	for i := range s.folders.Folders {
		f := &s.folders.Folders[i]
		own, other := chat[f.ID], coding[f.ID]
		if f.Coding {
			own, other = other, own
		}
		if !other {
			continue
		}
		changed = true
		if !own {
			f.Coding = !f.Coding
			continue
		}
		twin := ChatFolder{ID: NewID(), Name: f.Name, Coding: !f.Coding, Created: f.Created}
		for chatID, folder := range s.folders.Chats {
			if c, ok := s.index[chatID]; ok && folder == f.ID && c.Coding == twin.Coding {
				s.folders.Chats[chatID] = twin.ID
			}
		}
		twins = append(twins, twin)
	}
	s.folders.Folders = append(s.folders.Folders, twins...)
	return changed
}

func (s *Store) saveFoldersLocked() error {
	if err := os.MkdirAll(paths.ChatsDir(), 0o755); err != nil {
		return err
	}
	return writeJSON(s.foldersFile(), s.folders)
}

// folderOfLocked is the folder a chat is filed in, or "". A folder of the
// other mode never counts.
func (s *Store) folderOfLocked(c ChatSummary) string {
	id := s.folders.Chats[c.ID]
	for _, f := range s.folders.Folders {
		if f.ID == id && f.Coding == c.Coding && f.Agent == c.Agent {
			return id
		}
	}
	return ""
}

func modeName(coding, agent bool) string {
	switch {
	case coding:
		return "Coding"
	case agent:
		return "Agent"
	}
	return "Chat"
}

// folderName tidies a folder name: one line, not too long, never empty.
func folderName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60])
	}
	if name == "" {
		name = "New folder"
	}
	return name
}

// ChatFolders lists the folders of both modes by name.
func (s *Store) ChatFolders() []ChatFolder {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := append([]ChatFolder{}, s.folders.Folders...)
	sort.SliceStable(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	return list
}

// CreateChatFolder makes a folder for the chats of a mode: chat, coding or
// agent.
func (s *Store) CreateChatFolder(name, mode string) (ChatFolder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := ChatFolder{ID: NewID(), Name: folderName(name), Coding: mode == "coding", Agent: mode == "agent", Created: time.Now()}
	s.folders.Folders = append(s.folders.Folders, f)
	return f, s.saveFoldersLocked()
}

func (s *Store) RenameChatFolder(id, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.folders.Folders {
		if s.folders.Folders[i].ID == id {
			s.folders.Folders[i].Name = folderName(name)
			return s.saveFoldersLocked()
		}
	}
	return errors.New("that folder no longer exists")
}

// DeleteChatFolder removes a folder. Its chats are kept, back among the rest.
func (s *Store) DeleteChatFolder(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.folders.Folders[:0]
	for _, f := range s.folders.Folders {
		if f.ID != id {
			kept = append(kept, f)
		}
	}
	s.folders.Folders = kept
	for chat, folder := range s.folders.Chats {
		if folder == id {
			delete(s.folders.Chats, chat)
		}
	}
	return s.saveFoldersLocked()
}

// FileChat puts a chat in a folder of its mode, or takes it out of its folder
// when folderID is "".
func (s *Store) FileChat(chatID, folderID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.index[chatID]
	if !ok {
		return errors.New("that chat no longer exists")
	}
	if folderID == "" {
		delete(s.folders.Chats, chatID)
		return s.saveFoldersLocked()
	}
	for _, f := range s.folders.Folders {
		if f.ID == folderID {
			if f.Coding != c.Coding || f.Agent != c.Agent {
				return fmt.Errorf("That folder is for %s mode. Choose a folder made in %s mode.", modeName(f.Coding, f.Agent), modeName(c.Coding, c.Agent))
			}
			s.folders.Chats[chatID] = folderID
			return s.saveFoldersLocked()
		}
	}
	return errors.New("that folder no longer exists")
}
