// Package chat runs conversations: it prepares everything the model needs
// (files, web results, spreadsheets), streams the answer to the app, keeps
// the conversation within the model's memory, and saves the result.
package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"openclose/internal/agent"
	"openclose/internal/apps"
	"openclose/internal/coding"
	"openclose/internal/docs"
	"openclose/internal/llama"
	"openclose/internal/mail"
	"openclose/internal/search"
	"openclose/internal/sheets"
	"openclose/internal/store"
)

type Event struct {
	RequestID string         `json:"requestId,omitempty"`
	Detail    string         `json:"detail,omitempty"`
	Action    *store.Action  `json:"action,omitempty"`
	Change    *store.Change  `json:"change,omitempty"` // with an approval: the file change to review
	ChatID    string         `json:"chatId"`
	MessageID string         `json:"messageId"`
	Type      string         `json:"type"` // status, sources, thinking, content, done, error, title, compacted
	Text      string         `json:"text,omitempty"`
	Sources   []store.Source `json:"sources,omitempty"`
	Message   *store.Message `json:"message,omitempty"`
	Title     string         `json:"title,omitempty"`
	Used      int            `json:"used,omitempty"`
	Max       int            `json:"max,omitempty"`
	// Command is what the AI is running, with a status. The side panel
	// shows what it prints.
	Command string `json:"command,omitempty"`

	Goal *store.Goal `json:"goal,omitempty"` // with a goal event; none when it was ended

	Interrupted bool `json:"-"` // stop or failure pauses automatic follow-ups
}

type SendRequest struct {
	Coding        bool     `json:"coding"`
	Agent         bool     `json:"agent"`
	Goal          bool     `json:"goal"` // keep working until it is reached (goals.go)
	Folders       []string `json:"folders"`
	Permission    string   `json:"permission"`
	Effort        string   `json:"effort"`
	ChatID        string   `json:"chatId"`
	Text          string   `json:"text"`
	AttachmentIDs []string `json:"attachmentIds"`
	WebSearch     bool     `json:"webSearch"`
	SheetMode     bool     `json:"sheetMode"`
	ModelID       string   `json:"modelId"`
	Regenerate    bool     `json:"regenerate"`
	SkillIDs      []string `json:"skillIds,omitempty"` // skills the user picked for this message
	auto          bool     // the app goes on with a goal
}

type SendResult struct {
	ChatID      string        `json:"chatId"`
	UserMessage store.Message `json:"userMessage"`
	AssistantID string        `json:"assistantId"`
	IsNew       bool          `json:"isNew"`
}

type Service struct {
	Store  *store.Store
	LLM    *llama.Server
	Search *search.Engine
	// EnsureModel loads the model a reply is written with and keeps it loaded
	// until done is called. It calls waiting if other replies have to end first.
	EnsureModel func(ctx context.Context, modelID string, waiting func()) (id string, done func(), err error)
	Emit        func(Event)
	Shell       coding.Shell // the user's own terminal, see coding.Session

	mu        sync.Mutex
	running   map[string]context.CancelFunc
	lives     map[string]*coding.Live       // what each reply being written has open, and web apps kept from earlier ones
	commands  map[string]*coding.CommandLog // what the AI ran in each chat since the app started
	desks     map[string]*apps.Desk         // the apps each chat may use
	approvals map[string]chan bool
	sendMu    sync.Mutex
	textMu    sync.Mutex
	images    map[string]string
	promptTPS float64 // measured reading speed of the loaded model (tokens/s)

	// OnMemory hears what the AI saved to memory after a chat (memory.go).
	OnMemory func(saved []string)
	// OnSkill hears that the AI wrote, changed or suggested a skill (skills.go).
	OnSkill func(store.SkillChange)
	// OnContacts hears that the AI saved a contact, and OnGoalReply that the
	// app had it write a reply by itself.
	OnContacts  func()
	OnGoalReply func(chatID string)
	// Files finds files on this computer for agent mode, and TakeFile copies
	// one into the library so a reply can show it.
	Files    *agent.Finder
	TakeFile func(path, name string) (store.File, error)
	found    map[string][]string // the files each agent chat has spoken of
	mailFrom func() string       // the connected Gmail, or ""
	mailSend func(ctx context.Context, name string, m mail.Message) error
	goals    goalClock
	review   review
	ahead    ahead
}

// readingBudget is how many tokens of extra material (web pages) fit into
// about `seconds` of reading on this computer, within the model's memory.
func (s *Service) readingBudget(nCtx int, seconds float64) int {
	return max(1200, min(s.readIn(seconds), nCtx*28/100))
}

// readIn is about how many tokens the loaded model reads in that time.
func (s *Service) readIn(seconds float64) int {
	s.mu.Lock()
	tps := s.promptTPS
	s.mu.Unlock()
	if tps <= 0 {
		tps = 250 // unknown yet: assume a modest CPU
	}
	return int(tps * seconds)
}

// readSpeed remembers how fast the model read, if it read enough to tell.
func (s *Service) readSpeed(res llama.Result) {
	if res.PromptPerSec > 0 {
		s.mu.Lock()
		s.promptTPS = res.PromptPerSec
		s.mu.Unlock()
	}
}

// fileBudget is how many tokens of attached files go with a message: up to 45%
// of what the model can keep in mind, as far as it can read that in about three
// minutes. A slow computer still reads what fits in 45% of 32K.
func (s *Service) fileBudget(nCtx int) int {
	return min(nCtx*45/100, max(14700, s.readIn(180)))
}

// notesBudget is how many tokens of a chat are read to condense it. That may
// take four minutes in all, so reading gets two and a half.
func (s *Service) notesBudget(nCtx int) int {
	return min(nCtx*55/100, max(4000, s.readIn(150)))
}

func New(st *store.Store, llm *llama.Server, se *search.Engine) *Service {
	s := &Service{Store: st, LLM: llm, Search: se, running: map[string]context.CancelFunc{}, Files: &agent.Finder{}, lives: map[string]*coding.Live{}, commands: map[string]*coding.CommandLog{}, images: map[string]string{}}
	s.review.ask = s.askModel
	s.mailFrom, s.mailSend = mail.Connected, mail.Send
	return s
}

func (s *Service) emit(e Event) {
	if s.Emit != nil {
		s.Emit(e)
	}
}

// Busy reports whether a reply is being written in this chat.
func (s *Service) Busy(chatID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.running[chatID]
	return ok
}

// Writing says whether a reply is being written in any chat.
func (s *Service) Writing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.running) > 0
}

// WatchBrowser shows the browser the AI is using for the reply being written
// in a chat, for the side panel. after is the last picture the panel has.
func (s *Service) WatchBrowser(chatID string, after int) coding.Screen {
	if live := s.live(chatID); live != nil {
		return live.Watch(after)
	}
	return coding.Screen{}
}

// AIAddresses are the web apps the AI has running, those of this chat first.
func (s *Service) AIAddresses(chatID string) []string {
	var out []string
	for _, live := range s.allLives() {
		if live == s.live(chatID) {
			out = append(live.Addresses(), out...)
		} else {
			out = append(out, live.Addresses()...)
		}
	}
	return out
}

// StopApp stops the AI's web app at an address, whichever chat it is from.
func (s *Service) StopApp(address string) bool {
	for _, live := range s.allLives() {
		if live.StopAt(address) {
			return true
		}
	}
	return false
}

// StopProjectApps stops the web apps kept from a project.
func (s *Service) StopProjectApps(project string) {
	for _, live := range s.allLives() {
		live.StopProject(project)
	}
}

// EndApps stops everything the AI has running in a chat, or in all with "".
// What a reply being written has open goes when it ends.
func (s *Service) EndApps(chatID string) {
	s.mu.Lock()
	if delete(s.desks, chatID); chatID == "" {
		clear(s.desks)
	}
	var ending []*coding.Live
	for id, live := range s.lives {
		if chatID == "" || id == chatID {
			ending = append(ending, live)
			if s.running[id] == nil {
				delete(s.lives, id)
			}
		}
	}
	s.mu.Unlock()
	for _, live := range ending {
		live.End()
	}
}

func (s *Service) allLives() []*coding.Live {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Collect(maps.Values(s.lives))
}

// wake gives a reply what lasts while it is written, with the web apps that
// earlier replies in the chat left running.
func (s *Service) wake(chatID string) *coding.Live {
	live := s.live(chatID)
	if live == nil {
		live = coding.NewLive()
	}
	live.Wake()
	s.mu.Lock()
	s.lives[chatID] = live
	s.mu.Unlock()
	return live
}

// Commands is what the AI ran in a chat, for the side panel. after is the
// last change the panel has.
func (s *Service) Commands(chatID string, after int) coding.Commands {
	s.mu.Lock()
	log := s.commands[chatID]
	s.mu.Unlock()
	return log.Since(after)
}

// commandLog is where a chat's commands are kept, from its first reply on.
func (s *Service) commandLog(chatID string) *coding.CommandLog {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.commands[chatID] == nil {
		s.commands[chatID] = &coding.CommandLog{}
	}
	return s.commands[chatID]
}

// ForgetCommands forgets what the AI ran in a chat, or in all with "".
func (s *Service) ForgetCommands(chatID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if chatID == "" {
		clear(s.commands)
	}
	delete(s.commands, chatID)
}

func (s *Service) live(chatID string) *coding.Live {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lives[chatID]
}

// Stop interrupts the reply being written in a chat.
func (s *Service) Stop(chatID string) {
	s.mu.Lock()
	if c, ok := s.running[chatID]; ok {
		c()
	}
	s.mu.Unlock()
}

// StopAll interrupts every reply being written and waits (briefly) for them
// to finish saving, so nothing is written to disk afterwards. Goals rest
// until StartGoals.
func (s *Service) StopAll() {
	s.holdGoals()
	s.mu.Lock()
	for _, c := range s.running {
		c()
	}
	s.mu.Unlock()
	for i := 0; i < 100; i++ {
		s.mu.Lock()
		n := len(s.running)
		s.mu.Unlock()
		if n == 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	s.EndApps("")
	s.ahead.stop()
	s.review.stop()
}

// Send starts a reply in the background and returns immediately.
func (s *Service) Send(req SendRequest) (SendResult, error) {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	req.Text = strings.TrimSpace(req.Text)
	if req.Text == "" && len(req.AttachmentIDs) == 0 && !req.Regenerate {
		return SendResult{}, errors.New("empty message")
	}
	if req.ChatID != "" && s.Busy(req.ChatID) {
		return SendResult{}, errors.New("still answering the previous message")
	}
	var chat store.Chat
	isNew := false
	if req.ChatID != "" {
		c, err := s.Store.GetChat(req.ChatID)
		if err != nil {
			return SendResult{}, errors.New("that conversation could not be found")
		}
		chat = c
	} else {
		now := time.Now()
		chat = store.Chat{ID: store.NewID(), Title: "", Created: now, Updated: now}
		isNew = true
	}

	if !isNew && (chat.Coding != req.Coding || chat.Agent != req.Agent) || req.Coding && req.Agent {
		return SendResult{}, errors.New("Start a new conversation to switch modes.")
	}
	if req.Coding {
		if req.Regenerate {
			return SendResult{}, errors.New("Send a follow-up to revise project changes.")
		}
		session := coding.Session{Folders: req.Folders, Permission: req.Permission}
		if err := session.Validate(); err != nil {
			return SendResult{}, err
		}
		chat.Coding = true
		chat.Folders = req.Folders
		req.SheetMode = false
		req.WebSearch = false
	}
	if req.Agent {
		if req.Regenerate {
			return SendResult{}, errors.New("Ask again in a new message. Trying again could send an email twice.")
		}
		chat.Agent = true
		req.SheetMode = false
		req.WebSearch = false // its own switch decides, in Settings
	}
	var user store.Message
	if req.Regenerate {
		for len(chat.Messages) > 0 && chat.Messages[len(chat.Messages)-1].Role == "assistant" {
			chat.Messages = chat.Messages[:len(chat.Messages)-1]
		}
		if len(chat.Messages) == 0 {
			return SendResult{}, errors.New("nothing to redo")
		}
		user = chat.Messages[len(chat.Messages)-1]
		req.WebSearch = user.WebSearch
		req.Text = user.Content
	} else {
		user = store.Message{ID: store.NewID(), Role: "user", Content: req.Text, WebSearch: req.WebSearch, Created: time.Now(), Auto: req.auto}
		// Only the first: a message that waited in line may carry a level the
		// user has changed since.
		if chat.Effort == "" {
			chat.Effort = req.Effort
		}
		for _, id := range req.AttachmentIDs {
			if f, ok := s.Store.GetFile(id); ok {
				f.ChatID = chat.ID
				user.Attachments = append(user.Attachments, f)
			}
		}
		for _, k := range s.Store.ActiveSkills(chat.Coding) {
			if slices.Contains(req.SkillIDs, k.ID) {
				user.Skills = append(user.Skills, k.Name)
			}
		}
		chat.Messages = append(chat.Messages, user)
	}
	if !chat.Coding && chat.MemoryIDs == nil {
		chat.MemoryIDs = s.Store.LearnedIDs()
	}
	chat.Updated = time.Now()
	if chat.Title == "" {
		chat.Title = quickTitle(req.Text, user.Attachments)
	}
	if err := s.Store.SaveChat(chat); err != nil {
		return SendResult{}, err
	}
	if chat.Agent {
		s.goalAsked(chat.ID, req)
	}

	asstID := store.NewID()
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.running[chat.ID] = cancel
	s.mu.Unlock()
	s.review.pause() // a reply always comes before looking back
	go s.run(ctx, chat.ID, user.ID, asstID, req, isNew)
	if req.auto && s.OnGoalReply != nil {
		s.OnGoalReply(chat.ID)
	}
	return SendResult{ChatID: chat.ID, UserMessage: user, AssistantID: asstID, IsNew: isNew}, nil
}

func quickTitle(text string, atts []store.File) string {
	t := strings.Join(strings.Fields(text), " ")
	if t == "" && len(atts) > 0 {
		return atts[0].Name
	}
	r := []rune(t)
	if len(r) > 48 {
		cut := string(r[:48])
		if i := strings.LastIndex(cut, " "); i > 20 {
			cut = cut[:i]
		}
		return cut + "…"
	}
	return t
}

// release marks a chat as free again. It runs just before the final "done"
// event, so a queued message can be sent the moment the interface sees it.
func (s *Service) release(chatID string) {
	s.mu.Lock()
	delete(s.running, chatID)
	s.mu.Unlock()
	s.LookBackSoon()
}

func (s *Service) run(ctx context.Context, chatID, userID, asstID string, req SendRequest, isNew bool) {
	var actions []store.Action
	emit := func(e Event) { e.ChatID = chatID; e.MessageID = asstID; s.emit(e) }
	started := time.Now()
	status := func(t string) { s.emit(Event{ChatID: chatID, MessageID: asstID, Type: "status", Text: t}) }
	// Another reply may load another model once this one is done with its own.
	letGo := func() {}
	defer func() { letGo() }()
	fail := func(err error) {
		letGo()
		msg := err.Error()
		if errors.Is(err, context.Canceled) {
			msg = ""
		}
		chat, gerr := s.Store.GetChat(chatID)
		if gerr != nil {
			s.release(chatID)
			emit(Event{Type: "done", Interrupted: true})
			return
		}
		m := store.Message{ID: asstID, Role: "assistant", Error: msg, Actions: actions, Created: time.Now()}
		chat.Messages = append(chat.Messages, m)
		_ = s.Store.SaveChat(chat)
		if chat.Agent {
			s.goalTurn(chatID, nil, msg == "", msg)
		}
		s.release(chatID)
		s.emit(Event{ChatID: chatID, MessageID: asstID, Type: "done", Message: &m, Interrupted: true})
		if msg != "" {
			s.emit(Event{ChatID: chatID, MessageID: asstID, Type: "error", Text: msg})
		}
	}

	if s.LLM.Running() == "" || (req.ModelID != "" && s.LLM.Running() != req.ModelID) {
		status("Getting the AI ready…")
	}
	modelID, done, err := s.EnsureModel(ctx, req.ModelID, func() {
		status("Waiting for another chat's reply to finish, because it uses a different model…")
	})
	if err != nil {
		fail(err)
		return
	}
	letGo = done
	chat, err := s.Store.GetChat(chatID)
	if err != nil {
		fail(err)
		return
	}
	settings := s.Store.Settings()
	nCtx := s.LLM.NCtx()
	if nCtx <= 0 {
		nCtx = 8192
	}
	userIdx := -1
	for i := range chat.Messages {
		if chat.Messages[i].ID == userID {
			userIdx = i
		}
	}
	if userIdx < 0 {
		fail(errors.New("message not found"))
		return
	}
	user := chat.Messages[userIdx]

	// Spreadsheet mode stays on for the rest of a chat once used, so the
	// instructions (and the engine's cache) remain stable.
	hasSheet := false
	for _, a := range user.Attachments {
		if a.Kind == "sheet" {
			hasSheet = true
			chat.ActiveSheet = a.ID
		}
	}
	if !chat.Coding && !chat.Agent && (req.SheetMode || hasSheet || wantsSheet(user.Content)) {
		chat.SheetMode = true
	}

	// With the web button on, models that can call tools decide for
	// themselves whether to search and what to search for. Older models
	// can't, so the app searches for them before they answer.
	useTools := req.WebSearch && s.LLM.ToolCalls()
	if chat.Agent && !s.LLM.ToolCalls() {
		fail(errors.New("This model can't use tools, which agent mode needs. Choose another model."))
		return
	}
	// Skills count as instructions, so a chat without a system prompt gets
	// only the ones the user picks for a message.
	var skills []store.Skill
	if !settings.SystemPromptOff || chat.Coding || chat.Agent || chat.SheetMode {
		skills = s.Store.ActiveSkills(chat.Coding)
	}
	if req.Regenerate {
		saveToolLog(chatID, user.ID, nil) // forget the searches of the reply being redone
	}

	// ---- Build what we send with this message (or reuse it on "redo").
	var sources []search.Result
	var queries []string
	var trimmed []string // attached files too long to read in full
	skill := &skillUse{s: s, coding: chat.Coding, asked: asksForSkill.MatchString(user.Content)}
	var ag *agentRun // in agent mode
	skill.ownWords = func() bool { return len(sources) == 0 && (ag == nil || !ag.outside) && onlyOwnWords(chat) }
	goal, hasGoal := s.Store.Goal(chatID)
	ctxFile := filepath.Join(store.ContextDir(chatID), user.ID+".txt")
	sent, readErr := os.ReadFile(ctxFile)
	if readErr != nil || !req.Regenerate {
		docBudget := s.fileBudget(nCtx) * 7 / 2 // characters
		var b strings.Builder
		if user.Auto {
			b.WriteString(goalNudge(goal, time.Now()))
		} else {
			b.WriteString(user.Content)
		}
		readDoc := false
		for _, a := range user.Attachments {
			switch a.Kind {
			case "document":
				status("Reading " + a.Name + "…")
				text, err := s.docText(a)
				if err != nil {
					fmt.Fprintf(&b, "\n\n[Attached file %q could not be read: %s]", a.Name, err.Error())
					continue
				}
				fitted, partial := docs.FitToBudget(text, user.Content, docBudget/max(1, len(user.Attachments)))
				note := ""
				if partial {
					note = " (long file — showing the parts most relevant to the question)"
					trimmed = append(trimmed, a.Name)
				}
				fmt.Fprintf(&b, "\n\n<file name=%q%s>\n%s\n</file>", a.Name, note, fitted)
				readDoc = true
			case "sheet":
				status("Reading " + a.Name + "…")
				md, _, err := sheets.ToMarkdown(a.Path, docBudget/12)
				if err != nil {
					fmt.Fprintf(&b, "\n\n[Attached spreadsheet %q could not be read: %s]", a.Name, err.Error())
					continue
				}
				fmt.Fprintf(&b, "\n\n<spreadsheet name=%q>\n%s</spreadsheet>", a.Name, md)
			case "image":
				if !s.LLM.Vision() {
					fmt.Fprintf(&b, "\n\n[The user attached a picture (%s), but the current model can't see images.]", a.Name)
				}
			}
		}
		// Said here, only when it applies, rather than in every system prompt.
		if readDoc {
			b.WriteString("\n\n" + attachmentNote)
		}
		// Editing a spreadsheet made earlier in this chat: show its current state.
		if chat.SheetMode && !hasSheet && chat.ActiveSheet != "" {
			if f, ok := s.Store.GetFile(chat.ActiveSheet); ok {
				if md, _, err := sheets.ToMarkdown(f.Path, docBudget/12); err == nil {
					fmt.Fprintf(&b, "\n\n<current_spreadsheet name=%q>\n%s</current_spreadsheet>", f.Name, md)
				}
			}
		}
		if req.WebSearch && !useTools {
			status("Searching the web…")
			q := s.searchQuery(ctx, chat, userIdx)
			if wantsPicture(user.Content) {
				pics, note := s.findImages(ctx, chatID, q, status)
				actions = append(actions, pics...)
				for _, pic := range pics {
					emit(Event{Type: "action", Action: &pic})
				}
				b.WriteString("\n\n" + note)
			}
			res, err := s.Search.Search(ctx, q, 6)
			if err != nil {
				if ctx.Err() != nil {
					fail(ctx.Err())
					return
				}
				b.WriteString("\n\n[Web search was requested but is unavailable right now. Answer from your own knowledge and say that you couldn't check the web.]")
			} else if len(res) > 0 {
				status(fmt.Sprintf("Reading %d web pages…", min(4, len(res))))
				// Keep reading time short: page excerpts are sized to how fast
				// this computer processes text (~12 s), so CPU-only PCs stay snappy.
				perPage := s.readingBudget(nCtx, 12) * 35 / 10 / 4
				s.Search.Enrich(ctx, res, 4, max(500, min(perPage, 6000)))
				sources = res
				queries = []string{q}
				s.emit(Event{ChatID: chatID, MessageID: asstID, Type: "sources", Sources: storeSources(sources)})
				b.WriteString("\n\n" + sourcesPrompt(res))
			}
		}
		if !settings.SystemPromptOff || chat.Coding || chat.Agent || chat.SheetMode {
			b.WriteString(newDay(&chat, userIdx, time.Now()))
		}
		if chat.Coding {
			b.WriteString(taskNote(chat.Messages[:userIdx]))
			b.WriteString(appNote(chat.Messages[:userIdx], s.live(chatID).Running()))
		}
		if chat.Agent && !user.Auto {
			b.WriteString(s.contactNote(user.Content))
			if hasGoal && req.Goal {
				b.WriteString(goalNote(goal, goal.Text == user.Content))
			}
		}
		text, chosen := chosenSkills(user.Skills, s.Store.ActiveSkills(chat.Coding))
		b.WriteString(text)
		if s.LLM.ToolCalls() {
			b.WriteString(newSkillList(&chat, userIdx, skills, nCtx))
			if k := bestSkill(user.Content, skills); k != nil && len(chosen) == 0 && !skill.asked { // asked is about skills themselves
				fmt.Fprintf(&b, "\n\n[Note from the app: the user's saved skill %s may be for this. If it is, call use_skill with that name first.]", k.Name)
			}
		} else if k := bestSkill(user.Content, skills); k != nil && len(chosen) == 0 {
			b.WriteString("\n\n" + skillText(*k) + "\n[Note from the app: this is one of the user's saved skills. " + followSkill + "]")
			chosen = append(chosen, *k)
		}
		for _, k := range chosen {
			skill.note(k)
		}
		sent = []byte(b.String())
		_ = os.MkdirAll(store.ContextDir(chatID), 0o755)
		_ = os.WriteFile(ctxFile, sent, 0o644)
	} else {
		skill.used = slices.Clone(user.Skills) // they are in what was sent before
		// The first skill may have come after that.
		if chat.SkillList == "" {
			chat.SkillList = skillList(skills, nCtx)
		}
	}
	if ctx.Err() != nil {
		fail(ctx.Err())
		return
	}

	// ---- Assemble the conversation, condensing older parts if needed.
	var msgs []llama.Message
	est := 0
	var agentTools []llama.Tool
	toolRoom := 0
	if chat.Agent {
		agentTools = s.agentTools(settings, hasGoal, skills, chat.SkillList)
		toolRoom = toolsTokens(agentTools)
	}
	build := func(text string) {
		msgs, est = s.buildMessages(chat, userIdx, text, settings)
		est += toolRoom
	}
	if !chat.Coding {
		build(string(sent))
	}
	reserve := min(max(nCtx/4, 1024), 6144)
	if !chat.Coding && est+reserve > nCtx*9/10 {
		status("Summarizing earlier messages to make room…")
		if s.compact(ctx, &chat, userIdx) {
			s.emit(Event{ChatID: chatID, MessageID: asstID, Type: "compacted",
				Text: "To keep things running smoothly, earlier messages were summarized."})
			build(string(sent))
		}
		if est+reserve > nCtx*9/10 { // a single message is still too big: trim it
			over := (est + reserve - nCtx*9/10) * 35 / 10
			if over < len(sent) {
				trimmed := string(sent[:len(sent)-over]) + "\n[…the rest was too long to include]"
				build(trimmed)
			}
		}
	}
	_ = s.Store.SaveChat(chat)

	// ---- Stream the answer. A model that can search may first ask for one
	// or more searches: run each one, hand it the results, and let it go on.
	status("")
	var content, thinking strings.Builder
	var thinkDur time.Duration
	fl := newFlusher(40*time.Millisecond, func(kind, text string) {
		s.emit(Event{ChatID: chatID, MessageID: asstID, Type: kind, Text: text})
	})
	// While a long prompt is being read (big files, web pages, a long chat),
	// show how far along it is instead of a silent "Thinking".
	readingWhat := "Catching up on the conversation"
	switch {
	case len(user.Attachments) > 0:
		readingWhat = "Reading your files"
	case len(sources) > 0:
		readingWhat = "Reading the web pages"
	}
	var tools []llama.Tool
	if useTools {
		tools = []llama.Tool{webSearchTool, findImageTool}
	}
	skillCalls := 0
	if s.LLM.ToolCalls() && !chat.Coding && (!settings.SystemPromptOff || chat.SheetMode || chat.Agent) {
		if len(skills) > 0 && !chat.Agent {
			tools = append(tools, coding.UseSkillTool(chat.SkillList))
			skillCalls = maxSkillCalls
		}
		if !settings.NoAutoSkills && mentionsSkill(chat.Messages[:userIdx+1]) {
			tools = append(tools, saveSkillTool)
			skillCalls = maxSkillCalls
		}
	}
	// Apps the AI starts, and the browser it looks at them with, last until
	// this reply ends. Web apps stay up after it, for the user.
	live := s.wake(chatID)
	live.Libraries = !settings.NoWebLibraries
	if chat.Coding {
		live.Commands = s.commandLog(chatID)
	}
	defer func() {
		if live.Rest() {
			return
		}
		s.mu.Lock()
		if s.lives[chatID] == live {
			delete(s.lives, chatID)
		}
		s.mu.Unlock()
	}()
	session := s.codingSession(&chat, req, settings, len(skills) > 0, nCtx, live)
	session.Reply = asstID
	session.Approve = func(label, detail string, change *store.Change) bool {
		return s.approve(ctx, chatID, asstID, label, detail, "Working on the project…", change)
	}
	maxRounds := 1 + skillCalls
	if useTools {
		maxRounds += maxSearches + maxImageSearches
	}
	toolTokens, searches, pictureSearches, written := 0, 0, 0, 0
	if session.UseSkill != nil {
		session.UseSkill = skill.use
	}
	if session.SaveSkill != nil {
		session.SaveSkill = skill.save
	}
	if session.UseApp != nil {
		session.UseApp = func(ctx context.Context, c llama.ToolCall) (string, string) {
			return s.useApp(ctx, chatID, asstID, c, live, session.Budget, session.Vision, "Working on the project…")
		}
	}
	if session.Search != nil {
		budget := session.Budget
		session.Search = func(ctx context.Context, query string) string {
			if s.Store.Settings().NoCodingSearch { // it may have been switched off meanwhile
				return searchOff
			}
			if searches >= maxCodingSearches {
				return fmt.Sprintf("You have already searched %d times in this reply. Go on with what you have found.", maxCodingSearches)
			}
			before := len(sources)
			out, ran := s.webSearch(ctx, query, &sources, true, false, budget*10/35, nCtx, status)
			if ran {
				searches++
			}
			if len(sources) > before {
				emit(Event{Type: "sources", Sources: storeSources(sources)})
			}
			return out
		}
	}
	if chat.Coding {
		if !s.LLM.ToolCalls() {
			fl.close()
			fail(errors.New("This model cannot use project tools. Choose a model with tool support."))
			return
		}
		tools = session.Tools()
		maxRounds = maxCodingSteps
	}
	mostSearches, mostPictures := maxSearches, maxImageSearches
	if chat.Agent {
		ag = &agentRun{s: s, chat: chat, user: user, asstID: asstID, sent: string(sent), nCtx: nCtx, status: status, sources: &sources,
			approve: func(label, detail, then string) bool { return s.approve(ctx, chatID, asstID, label, detail, then, nil) }}
		tools = append(agentTools, tools...)
		maxRounds = maxAgentSteps
		if appsOn(settings) {
			maxRounds = maxAppSteps
		}
		ag.app = func(c llama.ToolCall) (string, string) {
			return s.useApp(ctx, chatID, asstID, c, live, max(2000, min(9000, nCtx*42/100)), session.Vision, "Working on it…")
		}
		mostSearches, mostPictures = maxAgentSearches, maxAgentSearches/2
	}
	steps := chat.Coding || chat.Agent // it works in many steps, with tools throughout
	var toolLog []llama.Message
	var res llama.Result
	// Why the reply stopped before the model was done, if it then tried to
	// carry on anyway: "limit", "stuck", or "unread" for a call the engine
	// couldn't read. The call is hidden and a note says how to continue.
	stuck, overran := false, ""
	pushed, push := false, "" // said once to an agent that stopped too soon
	planning := 0             // steps spent only on the model's task list, which don't count
	if !chat.Coding {
		s.ahead.stop()
	}
	for round := 0; ; round++ {
		// Once the steps are used up it has to answer, so the tools can't be
		// called any more. In coding and agent mode they stay in the prompt, which a
		// last note tells it to answer, so the engine can reuse what it has
		// already read of a long conversation.
		offer := tools
		last := round >= maxRounds
		if chat.Agent && appsOn(settings) && nCtx*9/10-reserve/2-est-toolTokens < 3500 {
			toolTokens = forgetLooks(toolLog)
		}
		if chat.Agent && round > 0 && nCtx*9/10-reserve/2-est-toolTokens < 500 {
			last = true // no room left for what another tool would answer
		}
		if last && !steps {
			offer = nil // it keeps asking to search: have it answer instead
		}
		if chat.Coding {
			msgs, toolLog, est, err = s.fitCode(ctx, &chat, userIdx, string(sent), settings, session, offer, toolLog, actions, nCtx, emit)
			if err != nil {
				break
			}
			toolTokens = 0
			if round == 0 {
				waited := false
				s.ahead.join(ctx, aheadKey(msgs, offer), func(pct int) {
					waited = true
					status(fmt.Sprintf("%s… %d%%", readingWhat, pct))
				})
				if waited {
					status("")
				}
			}
		}
		send := append(msgs[:len(msgs):len(msgs)], toolLog...)
		if last && steps {
			// Said last, as its own message, so the model can't miss it.
			finish := finishNote
			if chat.Agent {
				finish = agentFinish
			}
			send = append(send, llama.Message{Role: "user", Content: finish})
		} else if push != "" {
			send = append(send, llama.Message{Role: "user", Content: push})
			push = ""
		}
		tagParser := &thinkTags{}
		cutter := &callCut{steps: chat.Coding}
		// A generation that falls into a loop is stopped, and its text cut
		// back to one pass through the loop.
		roundCtx, endRound := context.WithCancel(ctx)
		roundStart := content.Len()
		looped := false
		lastPct, readingShown := -1, false
		var thinkStart, thinkEnd time.Time
		// Text from an earlier round is kept; start the new text on a new paragraph.
		textGap, thoughtGap := content.Len() > 0, thinking.Len() > 0
		think := func(t string) {
			if thinkStart.IsZero() {
				thinkStart = time.Now()
			}
			if thoughtGap {
				t, thoughtGap = paragraphBreak+t, false
			}
			thinking.WriteString(t)
			fl.add("thinking", t)
		}
		show := func(c string) {
			if c == "" || looped {
				return
			}
			if thinkEnd.IsZero() && !thinkStart.IsZero() {
				thinkEnd = time.Now()
			}
			if textGap {
				c, textGap = paragraphBreak+c, false
			}
			content.WriteString(c)
			fl.add("content", c)
			if !looped && strings.Contains(c, "\n") {
				if loop, cut := looping(content.String()[roundStart:]); loop {
					looped = true
					text := content.String()[:roundStart+cut]
					content.Reset()
					content.WriteString(strings.TrimRight(text, "\n"))
					endRound()
				}
			}
		}
		res, err = s.LLM.Stream(roundCtx, llama.Request{
			Messages: send, Tools: offer, NoTools: last, Effort: req.Effort, SerialTools: steps,
			MaxTokens: max(nCtx-est-toolTokens-64, 512), Temperature: tempFor(chat),
		}, func(d llama.Delta) {
			if d.ToRead > 0 {
				pct := int(d.Progress * 100)
				if d.ToRead >= 1500 && pct < 100 && pct >= lastPct+5 {
					lastPct = pct
					readingShown = true
					status(fmt.Sprintf("%s… %d%%", readingWhat, pct))
				}
				return
			}
			if readingShown {
				readingShown = false
				status("")
			}
			if d.Reasoning != "" {
				think(d.Reasoning)
			}
			if d.Content != "" {
				c, t := tagParser.feed(d.Content)
				if t != "" {
					think(t)
				}
				show(cutter.feed(c))
			}
		})
		if looped {
			err, res.ToolCalls, overran = nil, nil, "looped"
		} else {
			show(cutter.flush())
		}
		endRound()
		// A call on the last step can't be run, whether it came through as
		// text or the engine read it anyway. Step notes copied after a real
		// answer are just left out.
		unread := cutter.cut && !(cutter.copied && content.Len() > roundStart)
		if !looped && (unread && len(res.ToolCalls) == 0 || last && len(res.ToolCalls) > 0) {
			switch {
			case !last:
				overran = "unread"
			case stuck:
				overran = "stuck"
			default:
				overran = "limit"
			}
		}
		if !thinkStart.IsZero() {
			if thinkEnd.IsZero() {
				thinkEnd = time.Now()
			}
			thinkDur += thinkEnd.Sub(thinkStart)
		}
		written += res.CompletionTokens
		s.readSpeed(res)
		if res.PromptTokens > 0 {
			emit(Event{Type: "usage", Used: res.PromptTokens + res.CompletionTokens, Max: nCtx})
		}
		// Never honor a tool call if this turn didn't offer any tools.
		if err != nil || last || len(offer) == 0 || len(res.ToolCalls) == 0 || res.FinishReason == "length" {
			if ag != nil && err == nil && !last && !pushed && overran == "" && res.FinishReason != "length" {
				if push = ag.goOn(content.String()[roundStart:]); push != "" {
					pushed = true
					text := content.String()[:roundStart]
					content.Reset()
					content.WriteString(text)
					continue
				}
			}
			break
		}

		if steps {
			if len(res.ToolCalls) > 8 {
				err = errors.New("Too many actions at once. Ask for one thing at a time.")
				break
			}
			for i := range res.ToolCalls {
				res.ToolCalls[i].ID = fmt.Sprintf("code_%d_%d", round, i)
				// Invalid JSON would also break the next template render. Return a
				// correctable tool error using an empty argument object instead.
				if !json.Valid([]byte(res.ToolCalls[i].Function.Arguments)) {
					res.ToolCalls[i].Function.Arguments = "{}"
				}
			}
		}
		// Replay function results in the same order as the calls.
		fl.flush() // show what it wrote so far before the search status
		callAt := len(toolLog)
		// Its thinking is left out: later turns replay this without it, and
		// sending it now would make the engine re-read the pages next turn.
		toolLog = append(toolLog, llama.Message{Role: "assistant", Content: res.Content, ToolCalls: res.ToolCalls})
		toolTokens += toolMsgTokens(toolLog[callAt])
		for _, call := range res.ToolCalls {
			var out string
			switch {
			case chat.Coding:
				if ctx.Err() != nil {
					break
				}
				s.emit(Event{ChatID: chatID, MessageID: asstID, Type: "status", Text: "Working on the project…", Command: coding.CommandIn(call)})
				action := session.Call(ctx, call)
				// Remember where in the reply the AI was when it acted, so
				// screenshots show between the words written before and after.
				action.At = utf8.RuneCountInString(content.String())
				actions = append(actions, action)
				// If the model is stuck, make its next turn a final report.
				same := func(a store.Action) bool { return a.Label == action.Label && a.Result == action.Result }
				if n := len(actions); n >= 3 && same(actions[n-2]) && same(actions[n-3]) {
					maxRounds = round + 1
					stuck = true
				}
				emit(Event{Type: "action", Action: &action})
				out = coding.Clip(action.Result, session.Budget)
			case !slices.ContainsFunc(tools, func(t llama.Tool) bool { return t.Function.Name == call.Function.Name }):
				// Never run one that wasn't offered: web search may be off.
				names := make([]string, len(tools))
				for i, t := range tools {
					names[i] = t.Function.Name
				}
				out = fmt.Sprintf("There is no tool called %q. The tools are: %s.", call.Function.Name, strings.Join(names, ", "))
			case ag != nil && ag.handles(call.Function.Name):
				action := ag.call(ctx, call)
				action.At = utf8.RuneCountInString(content.String())
				actions = append(actions, action)
				same := func(a store.Action) bool { return a.Label == action.Label && a.Result == action.Result }
				if n := len(actions); n >= 3 && same(actions[n-2]) && same(actions[n-3]) {
					maxRounds = round + 1
					stuck = true
				}
				emit(Event{Type: "action", Action: &action})
				out = action.Result
			case call.Function.Name == useSkillTool.Function.Name:
				name, _, _ := coding.SkillArgs(call)
				status("Reading a skill…")
				out = skill.use(name)
			case call.Function.Name == saveSkillTool.Function.Name:
				status("Saving a skill…")
				out = skill.save(coding.SkillArgs(call))
			case call.Function.Name == findImageTool.Function.Name:
				if pictureSearches >= mostPictures {
					out = "You have already shown pictures for this message. Answer now."
					break
				}
				pictureSearches++
				pics, note := s.findImages(ctx, chatID, toolQuery(call.Function.Arguments), status)
				if ag != nil {
					ag.did, ag.outside = true, true
				}
				for _, a := range pics {
					a := a
					actions = append(actions, a)
					emit(Event{Type: "action", Action: &a})
				}
				out = note
			case searches >= mostSearches:
				out = fmt.Sprintf("You have already searched %d times for this message. Go on with the results you have.", mostSearches)
			default:
				q := toolQuery(call.Function.Arguments)
				room := nCtx*9/10 - reserve - est - toolTokens
				before := len(sources)
				var ran bool
				out, ran = s.webSearch(ctx, q, &sources, false, searches+1 >= mostSearches, room, nCtx, status)
				if ag != nil {
					ag.did = true
					ag.log = append(ag.log, out)
				}
				if ran {
					searches++
					queries = append(queries, q)
				}
				if len(sources) > before {
					s.emit(Event{ChatID: chatID, MessageID: asstID, Type: "sources", Sources: storeSources(sources)})
				}
			}
			if ctx.Err() != nil {
				break
			}
			msg := llama.Message{Role: "tool", ToolCallID: call.ID, Content: out}
			// A page the model looked at comes with a screenshot if it can see.
			if shot := live.TakeShot(); shot != "" && session.Vision {
				msg.Content = []llama.Part{{Type: "text", Text: out}, {Type: "image_url", ImageURL: &llama.ImageURL{URL: shot}}}
			}
			toolLog = append(toolLog, msg)
			toolTokens += toolMsgTokens(toolLog[len(toolLog)-1])
		}
		if ctx.Err() != nil {
			toolLog = toolLog[:callAt] // stopped mid-search: drop the unanswered request
			err = ctx.Err()
			break
		}
		if chat.Coding && !stuck && planning < 8 && onlyTasks(res.ToolCalls) {
			// Keeping a task list helps a model finish, so it costs no step.
			planning++
			maxRounds++
		}
		status("")
		if ag != nil && ag.stands != "" && strings.TrimSpace(res.Content) != "" {
			break // it said how the goal stands along with its last words
		}
		readingWhat = "Reading the web pages"
		if chat.Coding {
			readingWhat = "Reading project results"
		} else if chat.Agent {
			readingWhat = "Reading what it found"
		} else if searches+pictureSearches == 0 {
			readingWhat = "Reading the skill"
		}
	}
	live.Rest() // stop what it was using now rather than after the reply is saved
	fl.close()
	stopped := errors.Is(err, context.Canceled)
	if err != nil && !stopped {
		fail(err)
		return
	}

	raw := content.String()
	final := strings.TrimSpace(raw)
	placeActions(actions, raw, final)
	if len(sources) > 0 && final != "" && !chat.Coding { // [1, 2] in a coding reply may be code
		final = fixCitations(final, sources)
	}
	m := store.Message{
		ID: asstID, Role: "assistant", Content: final, Actions: actions, Thinking: strings.TrimSpace(thinking.String()),
		ModelID: modelID, Created: time.Now(), WebSearch: req.WebSearch, Sources: storeSources(sources), Skills: skill.used,
	}
	if steps {
		m.Sources = citedOnly(final, m.Sources)
	}
	if ag != nil {
		m.Files = ag.files
	}
	if thinkDur > 0 {
		m.ThinkingSec = thinkDur.Seconds()
	}
	m.Stats = &store.Stats{Tokens: written, TokensPerSec: res.TokensPerSec, Seconds: time.Since(started).Seconds()}
	if stopped {
		m.Notice = "Stopped."
	} else if res.FinishReason == "length" {
		m.Notice = "The reply was cut short because it got very long. Ask me to continue."
	} else if overran != "" {
		m.Notice = overranNotes[overran]
	}
	if len(trimmed) > 0 && !stopped {
		n := fmt.Sprintf("%q is long, so I read the parts most relevant to your question rather than every page.", trimmed[0])
		if len(trimmed) > 1 {
			n = "Some of your files are long, so I read the parts most relevant to your question rather than every page."
		}
		m.Notice = strings.TrimSpace(m.Notice + " " + n)
	}

	// ---- Spreadsheets: rebuild the workbook from the reply.
	if !stopped && chat.SheetMode && final != "" {
		if files, note := s.buildSheet(context.Background(), &chat, final, user.Content, status); len(files) > 0 || note != "" {
			m.Files = files
			if note != "" {
				m.Notice = strings.TrimSpace(m.Notice + " " + note)
			}
		}
		status("")
	}

	chat, err = s.reloadMerge(chatID, chat)
	if err != nil {
		fail(err)
		return
	}
	for i := range chat.Messages {
		if chat.Messages[i].ID == userID && (len(queries) > 0 || useTools) {
			chat.Messages[i].SearchQueries = queries
			chat.Messages[i].SearchQuery = ""
		}
	}
	chat.Messages = append(chat.Messages, m)
	chat.Updated = time.Now()
	chat.LastTokens = res.PromptTokens + res.CompletionTokens
	chat.LastLimit = nCtx
	_ = s.Store.SaveChat(chat)
	if !chat.Coding {
		saveToolLog(chatID, userID, toolLog)
		s.Store.LookBackLater(chatID)
	}
	if ag != nil {
		s.goalTurn(chatID, ag, stopped, "")
	}
	letGo()
	s.release(chatID)
	s.emit(Event{ChatID: chatID, MessageID: asstID, Type: "done", Message: &m, Interrupted: stopped, Used: chat.LastTokens, Max: nCtx})

	if !chat.Coding && (isNew || len(chat.Messages) <= 2) && !stopped && final != "" {
		go s.makeTitle(chatID, user.Content, final)
	}
}

// reloadMerge re-reads the chat (it may have been renamed meanwhile) and
// carries over fields this run changed.
func (s *Service) reloadMerge(chatID string, mine store.Chat) (store.Chat, error) {
	cur, err := s.Store.GetChat(chatID)
	if err != nil {
		return store.Chat{}, err
	}
	cur.Summary = mine.Summary
	cur.Compactions = mine.Compactions
	cur.SheetMode = mine.SheetMode
	cur.ActiveSheet = mine.ActiveSheet
	cur.SkillList, cur.SkillsAt, cur.SkillsSum = mine.SkillList, mine.SkillsAt, mine.SkillsSum
	cur.Day, cur.DayAt, cur.DayTold, cur.CanSearch = mine.Day, mine.DayAt, mine.DayTold, mine.CanSearch
	compacted := map[string]bool{}
	for _, m := range mine.Messages {
		if m.Compacted {
			compacted[m.ID] = true
		}
	}
	for i := range cur.Messages {
		if compacted[cur.Messages[i].ID] {
			cur.Messages[i].Compacted = true
		}
	}
	return cur, nil
}

func tempFor(chat store.Chat) float64 {
	if chat.Agent || chat.Coding {
		// They work through tools, where being exact beats variety. For agents
		// it was measured to help (see agentRules). For coding it made little
		// difference with a 4 GB model: 5 of 9 small jobs came out right, and 4
		// of 9 at the 0.7 of a chat.
		return 0.3
	}
	if chat.SheetMode {
		return 0.4
	}
	return 0.7
}

var sheetBlockRe = regexp.MustCompile("(?s)```+\\s*(?:sheet|xlsx|excel|spreadsheet|workbook)\\b.*?(```+|$)")

// buildMessages assembles the model's view of the conversation. Earlier user
// messages are replayed exactly as they were first sent.
func (s *Service) buildMessages(chat store.Chat, userIdx int, current string, st store.Settings) ([]llama.Message, int) {
	sys := systemPrompt(st, s.Store.Recall(&chat), &chat, chat.SheetMode)
	msgs := []llama.Message{}
	est := 0
	if sys != "" {
		msgs = append(msgs, llama.Message{Role: "system", Content: sys})
		est = estimateTokens(sys)
	}
	add := func(role string, content any, tokens int) {
		if n := len(msgs); n > 0 && msgs[n-1].Role == role {
			msgs[n-1].Content = mergeContent(msgs[n-1].Content, content)
		} else {
			msgs = append(msgs, llama.Message{Role: role, Content: content})
		}
		est += tokens
	}
	for i := 0; i < userIdx; i++ {
		m := chat.Messages[i]
		if m.Compacted {
			continue
		}
		switch m.Role {
		case "user":
			text := m.Content
			if b, err := os.ReadFile(filepath.Join(store.ContextDir(chat.ID), m.ID+".txt")); err == nil {
				text = string(b)
			}
			c, t := s.userContent(text, m.Attachments)
			add("user", c, t)
			// Searches the model ran while answering this message, if it
			// finished an answer.
			if next := i + 1; !chat.Coding && next < userIdx && chat.Messages[next].Role == "assistant" &&
				!chat.Messages[next].Compacted && strings.TrimSpace(chat.Messages[next].Content) != "" {
				for _, tm := range loadToolLog(chat.ID, m.ID) {
					msgs = append(msgs, tm)
					est += toolMsgTokens(tm)
				}
			}
		case "assistant":
			if strings.TrimSpace(m.Content) == "" && len(m.Actions) == 0 {
				continue
			}
			// A coding reply's last steps go back as the real calls and
			// results they were, so the model sees that it works by calling
			// tools. Shown only as prose, it goes on to narrate steps it never
			// takes. Older steps stay short notes.
			older := m.Actions
			said := withoutCalls(m.Content)
			if chat.Coding {
				var calls []llama.Message
				calls, older = pastCalls(i, m.Actions)
				// The older steps are noted in the user's turn, as the app's
				// record. Written into the reply, they looked like its own
				// words, and the model went on to write more of them.
				if notes := actionNotes(older, 1400); notes != "" {
					note := stepsNote + notes
					add("user", note, estimateTokens(note))
				}
				older = nil
				for _, c := range calls {
					msgs = append(msgs, c)
					est += toolMsgTokens(c)
				}
				said = withoutSteps(m.Content)
			}
			// An agent chat replays what its tools answered, unless a reply
			// was stopped before it said anything.
			if chat.Agent && strings.TrimSpace(m.Content) != "" {
				older = nil
			}
			// Replies saved before calls written as text were hidden may
			// still hold one. Don't show the model that as an example.
			text := said + actionNotes(older, 1400) + undoneNote(m)
			if len(m.Files) > 0 {
				text = sheetBlockRe.ReplaceAllString(text, "[Spreadsheet saved as "+m.Files[0].Name+"]")
			}
			add("assistant", text, estimateTokens(text))
		}
	}
	c, t := s.userContent(current, chat.Messages[userIdx].Attachments)
	add("user", c, t)
	return msgs, est
}

func mergeContent(a, b any) any {
	as, aok := a.(string)
	bs, bok := b.(string)
	if aok && bok {
		return as + "\n\n" + bs
	}
	toParts := func(x any) []llama.Part {
		if s, ok := x.(string); ok {
			return []llama.Part{{Type: "text", Text: s}}
		}
		return x.([]llama.Part)
	}
	return append(toParts(a), toParts(b)...)
}

func (s *Service) userContent(text string, atts []store.File) (any, int) {
	tokens := estimateTokens(text)
	var parts []llama.Part
	if s.LLM.Vision() {
		for _, a := range atts {
			if a.Kind != "image" {
				continue
			}
			if url, err := s.imageURL(a); err == nil {
				parts = append(parts, llama.Part{Type: "image_url", ImageURL: &llama.ImageURL{URL: url}})
				tokens += 300
			}
		}
	}
	if len(parts) == 0 {
		return text, tokens
	}
	return append(parts, llama.Part{Type: "text", Text: text}), tokens
}

func (s *Service) imageURL(f store.File) (string, error) {
	s.textMu.Lock()
	if u, ok := s.images[f.ID]; ok {
		s.textMu.Unlock()
		return u, nil
	}
	s.textMu.Unlock()
	u, err := docs.ImageDataURL(f.Path)
	if err != nil {
		return "", err
	}
	s.textMu.Lock()
	if len(s.images) > 24 {
		s.images = map[string]string{}
	}
	s.images[f.ID] = u
	s.textMu.Unlock()
	return u, nil
}

// docText extracts (and caches) a document's text.
func (s *Service) docText(f store.File) (string, error) {
	cache := docs.TextCachePath(f.ID)
	if b, err := os.ReadFile(cache); err == nil {
		return string(b), nil
	}
	t, err := docs.ExtractText(f.Path)
	if err != nil {
		return "", err
	}
	_ = os.WriteFile(cache, []byte(t), 0o644)
	return t, nil
}

func (s *Service) searchQuery(ctx context.Context, chat store.Chat, userIdx int) string {
	text := chat.Messages[userIdx].Content
	if userIdx == 0 {
		return queryFromMessage(text)
	}
	// Follow-up questions ("what about in Canada?") need the conversation to
	// make sense, so ask the model for a standalone query.
	var hist strings.Builder
	for i := max(0, userIdx-4); i < userIdx; i++ {
		m := chat.Messages[i]
		c := m.Content
		if len(c) > 400 {
			c = c[:400]
		}
		fmt.Fprintf(&hist, "%s: %s\n", strings.ToUpper(m.Role[:1])+m.Role[1:], c)
	}
	qctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := s.LLM.Complete(qctx, llama.Request{MaxTokens: 40, Temperature: 0.2, Messages: []llama.Message{
		{Role: "system", Content: "You write web search queries. Reply with only the query, nothing else."},
		{Role: "user", Content: "Conversation so far:\n" + hist.String() + "\nNew question: " + text + "\n\nWrite one short web search query (max 10 words) that would find the answer to the new question."},
	}})
	out = strings.Trim(strings.TrimSpace(strings.Split(out, "\n")[0]), `"'`)
	if err != nil || out == "" || len(out) > 200 {
		return queryFromMessage(text)
	}
	return out
}

func (s *Service) makeTitle(chatID, userText, reply string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if len(userText) > 600 {
		userText = userText[:600]
	}
	if len(reply) > 400 {
		reply = reply[:400]
	}
	out, err := s.LLM.Complete(ctx, llama.Request{MaxTokens: 24, Temperature: 0.3, Messages: []llama.Message{
		{Role: "system", Content: "You name conversations. Reply with only a short title of 2 to 6 words, no quotes, no punctuation at the end."},
		{Role: "user", Content: "User: " + userText + "\nAssistant: " + reply + "\n\nTitle:"},
	}})
	if err != nil {
		return
	}
	title := strings.TrimSpace(strings.Split(out, "\n")[0])
	title = strings.Trim(title, "\"'*#. ")
	title = strings.TrimPrefix(title, "Title: ")
	if title == "" || len([]rune(title)) > 60 {
		return
	}
	chat, err := s.Store.GetChat(chatID)
	if err != nil {
		return
	}
	chat.Title = title
	_ = s.Store.SaveChat(chat)
	s.emit(Event{ChatID: chatID, Type: "title", Title: title})
}

// flusher batches streamed text so the interface updates smoothly without
// flooding it with tiny events.
type flusher struct {
	mu     sync.Mutex
	emitMu sync.Mutex // one flush at a time, so flush() returns only once all text is out
	buf    map[string]*strings.Builder
	order  []string
	emit   func(kind, text string)
	stop   chan struct{}
	done   chan struct{}
}

func newFlusher(every time.Duration, emit func(kind, text string)) *flusher {
	f := &flusher{buf: map[string]*strings.Builder{}, emit: emit, stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				f.flush()
			case <-f.stop:
				f.flush()
				close(f.done)
				return
			}
		}
	}()
	return f
}

func (f *flusher) add(kind, text string) {
	f.mu.Lock()
	b, ok := f.buf[kind]
	if !ok {
		b = &strings.Builder{}
		f.buf[kind] = b
		f.order = append(f.order, kind)
	}
	b.WriteString(text)
	f.mu.Unlock()
}

func (f *flusher) flush() {
	f.emitMu.Lock()
	defer f.emitMu.Unlock()
	f.mu.Lock()
	var out [][2]string
	for _, k := range f.order {
		if b := f.buf[k]; b.Len() > 0 {
			out = append(out, [2]string{k, b.String()})
			b.Reset()
		}
	}
	f.mu.Unlock()
	for _, o := range out {
		f.emit(o[0], o[1])
	}
}

func (f *flusher) close() {
	close(f.stop)
	<-f.done
}

// thinkTags handles models that write <think>…</think> inside the answer.
type thinkTags struct {
	in      bool
	started bool
	pending string
}

func (t *thinkTags) feed(s string) (content, thinking string) {
	s = t.pending + s
	t.pending = ""
	var c, th strings.Builder
	for len(s) > 0 {
		if t.in {
			if i := strings.Index(s, "</think>"); i >= 0 {
				th.WriteString(s[:i])
				s = s[i+len("</think>"):]
				t.in = false
				continue
			}
			if k := partialSuffix(s, "</think>"); k > 0 {
				th.WriteString(s[:len(s)-k])
				t.pending = s[len(s)-k:]
				break
			}
			th.WriteString(s)
			break
		}
		if !t.started {
			trimmed := strings.TrimLeft(s, " \n")
			if strings.HasPrefix(trimmed, "<think>") {
				t.in, t.started = true, true
				s = strings.TrimPrefix(trimmed, "<think>")
				continue
			}
			if len(trimmed) < len("<think>") && strings.HasPrefix("<think>", trimmed) {
				t.pending = s
				break
			}
			t.started = true
		}
		c.WriteString(s)
		break
	}
	return c.String(), th.String()
}

func partialSuffix(s, tag string) int {
	for k := len(tag) - 1; k > 0; k-- {
		if strings.HasSuffix(s, tag[:k]) {
			return k
		}
	}
	return 0
}
