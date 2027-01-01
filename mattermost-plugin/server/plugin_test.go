package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

// fakeAPI answers only GetConfig; the embedded nil interface makes any other call panic, which a test would show.
type fakeAPI struct {
	plugin.API
	driver *string
	srv    *fakeServer
}

// fakeServer is the chat server's posts, accounts and the plugin's settings, for the tests of the agreement.
type fakeServer struct {
	posts       map[string]*model.Post
	users       map[string]string // id -> login
	settings    map[string]any
	siteURL     string          // the server's SiteURL setting ("": not set)
	failing     map[string]bool // logins whose lookup fails the way a busy server's does (a 500, not "no such user")
	seq         int
	sent        []*model.Post                                                 // the posts the plugin made, in order
	logs        []string                                                      // what it logged
	slash       func(args *model.CommandArgs) (*model.CommandResponse, error) // the answer of the command API (nil: no answer)
	personDMs   []string                                                      // the accounts the plugin opened a direct channel to (the edge excepted)
	failPost    func(p *model.Post) bool                                      // a post this says true of is refused by the server (nil: none is)
	admins      map[string]bool                                               // the accounts that hold the system administrator's permission
	botCalls    int                                                           // how many times EnsureBotUser was called
	deadBots    []string                                                      // the logins of retired bot accounts (GetBots with DeleteAt set)
	deactivated map[string]bool                                               // logins of accounts the server has deactivated
	isBot       map[string]bool                                               // logins of accounts the server returns with IsBot set
	fuzzy       bool                                                          // GetUserByUsername answers for a name that differs only in case
	bots        []string                                                      // the logins of the bot accounts (GetBots)
	botListErr  bool                                                          // GetBots fails (a server that cannot list its bots)
	botGetErr   map[string]bool                                               // GetBot fails for these account ids (a busy server)
	botGetOnce  map[string]bool                                               // GetBot fails once for these ids, then answers
	lookups     map[string]int                                                // how many times an account was asked for by its login
	botLists    int                                                           // how many pages of the bot list the server was asked for
	botErr      error                                                         // what EnsureBotUser answers instead of making the bot (nil: it makes it)
	errAfter    func(p *model.Post) bool                                      // a post this says true of is made, and the server still answers with an error (the answer was lost)
	members     map[string]map[string]bool                                    // channel id -> user id -> a member of the channel
	missing     map[string]bool                                               // channel ids the server does not know
}

func newFakeServer() *fakeServer {
	return &fakeServer{posts: map[string]*model.Post{}, users: map[string]string{}, settings: map[string]any{"Lang": "en"}, members: map[string]map[string]bool{}, missing: map[string]bool{}}
}

func (f fakeAPI) LoadPluginConfiguration(dest any) error {
	b, _ := json.Marshal(f.srv.settings)
	return json.Unmarshal(b, dest)
}

func (f fakeAPI) GetUserByUsername(name string) (*model.User, *model.AppError) {
	if f.srv.lookups == nil {
		f.srv.lookups = map[string]int{}
	}
	f.srv.lookups[name]++
	if f.srv.failing[name] {
		return nil, model.NewAppError("GetUserByUsername", "app.user.busy", nil, "", http.StatusInternalServerError)
	}
	for id, login := range f.srv.users {
		if login == name || f.srv.fuzzy && strings.EqualFold(login, name) {
			u := &model.User{Id: id, Username: login, IsBot: f.srv.isBot[login]}
			if f.srv.deactivated[login] {
				u.DeleteAt = 1
			}
			return u, nil
		}
	}
	return nil, model.NewAppError("GetUserByUsername", "app.user.missing", nil, "", http.StatusNotFound)
}

func (f fakeAPI) HasPermissionTo(uid string, _ *model.Permission) bool { return f.srv.admins[uid] }

func (f fakeAPI) GetPost(id string) (*model.Post, *model.AppError) {
	if p, ok := f.srv.posts[id]; ok {
		return p, nil
	}
	return nil, model.NewAppError("GetPost", "app.post.missing", nil, "", http.StatusNotFound)
}

func (f fakeAPI) GetPostThread(id string) (*model.PostList, *model.AppError) {
	list := &model.PostList{Posts: map[string]*model.Post{}}
	for pid, p := range f.srv.posts {
		if pid == id || p.RootId == id || f.srv.posts[id] != nil && p.RootId == f.srv.posts[id].RootId && p.RootId != "" {
			list.Posts[pid] = p
		}
	}
	return list, nil
}

// botOwners: the bots of the fake server and their owners.
var botOwners = map[string]string{"bot-alice": "alice", "bot-alice2": "alice", "bot-bob": "bob"}

func (f fakeAPI) GetBot(id string, _ bool) (*model.Bot, *model.AppError) {
	if f.srv.botGetOnce[id] {
		delete(f.srv.botGetOnce, id)
		return nil, model.NewAppError("GetBot", "app.bot.busy", nil, "", http.StatusInternalServerError)
	}
	if f.srv.botGetErr[id] {
		return nil, model.NewAppError("GetBot", "app.bot.busy", nil, "", http.StatusInternalServerError)
	}
	if o, ok := botOwners[id]; ok {
		return &model.Bot{UserId: id, OwnerId: o}, nil
	}
	return nil, model.NewAppError("GetBot", "app.bot.missing", nil, "", http.StatusNotFound)
}

func (f fakeAPI) GetBots(o *model.BotGetOptions) ([]*model.Bot, *model.AppError) {
	f.srv.botLists++
	if f.srv.botListErr {
		return nil, model.NewAppError("GetBots", "app.bot.busy", nil, "", http.StatusInternalServerError)
	}
	var all []*model.Bot
	owned := func(l string) string { // the owner the server holds for the bot (botOwners); alice when a test says nothing
		if o, ok := botOwners["id-"+l]; ok {
			return o
		}
		return "alice"
	}
	for _, l := range f.srv.bots {
		all = append(all, &model.Bot{UserId: "id-" + l, Username: l, OwnerId: owned(l)})
	}
	for _, l := range f.srv.deadBots {
		all = append(all, &model.Bot{UserId: "id-" + l, Username: l, OwnerId: owned(l), DeleteAt: 1})
	}
	from := o.Page * o.PerPage
	if from >= len(all) {
		return nil, nil
	}
	return all[from:min(len(all), from+o.PerPage)], nil
}

func (f fakeAPI) GetUser(id string) (*model.User, *model.AppError) {
	if id == "ghost" {
		return nil, model.NewAppError("GetUser", "app.user.missing", nil, "", http.StatusNotFound)
	}
	login := id
	if l, ok := f.srv.users[id]; ok {
		login = l
	}
	return &model.User{Id: id, Username: login, IsBot: f.srv.isBot[login]}, nil
}

func (f fakeAPI) GetConfig() *model.Config {
	c := &model.Config{}
	c.SqlSettings.DriverName = f.driver
	if f.srv != nil && f.srv.siteURL != "" {
		c.ServiceSettings.SiteURL = &f.srv.siteURL
	}
	return c
}

func newPlugin(driver string) *Plugin {
	return &Plugin{
		MattermostPlugin: plugin.MattermostPlugin{API: fakeAPI{driver: &driver, srv: newFakeServer()}},
		openStore:        func() (Store, error) { return NewMemoryStore(), nil },
		schedule:         func(*Plugin) (closer, error) { return nil, nil }, // the tests tick by hand, on a clock of their own
	}
}

func serve(t *testing.T, method, path string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	p := newPlugin("postgres")
	if err := p.OnActivate(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(method, path, nil)
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	p.ServeHTTP(nil, w, r)
	return w
}

func TestHealthOK(t *testing.T) {
	w := serve(t, http.MethodGet, "/api/v1/health", map[string]string{"Mattermost-User-Id": "u1"})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"ok"`) {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}

func TestHealthNeedsTheServerHeader(t *testing.T) {
	// Other identity-looking headers and queries are ignored: only Mattermost-User-Id counts.
	hdr := map[string]string{"X-Forwarded-User": "u1", "Authorization": "Bearer x", "X-User-Id": "u1"}
	w := serve(t, http.MethodGet, "/api/v1/health?user_id=u1", hdr)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("got %d, want 401", w.Code)
	}
}

func TestUnknownRouteAndMethod(t *testing.T) {
	h := map[string]string{"Mattermost-User-Id": "u1"}
	if w := serve(t, http.MethodGet, "/api/v1/nope", h); w.Code != http.StatusNotFound {
		t.Fatalf("route: got %d", w.Code)
	}
	if w := serve(t, http.MethodPost, "/api/v1/health", h); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("method: got %d", w.Code)
	}
}

func TestActivateRefusesNonPostgres(t *testing.T) {
	for _, d := range []string{"mysql", ""} {
		err := newPlugin(d).OnActivate()
		if err == nil || !strings.Contains(err.Error(), "PostgreSQL") {
			t.Fatalf("driver %q: err = %v", d, err)
		}
	}
	if err := newPlugin("postgres").OnActivate(); err != nil {
		t.Fatal(err)
	}
}

// The plugin's own posts: its bot, its direct messages and the channel of the runs' threads.

func (f fakeAPI) EnsureBotUser(b *model.Bot) (string, error) {
	f.srv.botCalls++
	if f.srv.botErr != nil {
		return "", f.srv.botErr
	}
	f.srv.users["pbot"] = b.Username
	return "pbot", nil
}

func (f fakeAPI) CreatePost(p *model.Post) (*model.Post, *model.AppError) {
	if f.srv.failPost != nil && f.srv.failPost(p) {
		return nil, model.NewAppError("CreatePost", "app.post.busy", nil, "", http.StatusInternalServerError)
	}
	f.srv.seq++
	c := p.Clone()
	c.Id = "post" + strconv.Itoa(f.srv.seq)
	c.CreateAt = int64(f.srv.seq)
	f.srv.posts[c.Id] = c
	f.srv.sent = append(f.srv.sent, c)
	if f.srv.errAfter != nil && f.srv.errAfter(p) {
		return nil, model.NewAppError("CreatePost", "app.post.lost", nil, "", http.StatusInternalServerError)
	}
	return c, nil
}

func (f fakeAPI) DeletePost(id string) *model.AppError {
	delete(f.srv.posts, id)
	return nil
}

func (s *fakeServer) personDMsCount() int { return len(s.personDMs) }

func (f fakeAPI) GetDirectChannel(a, b string) (*model.Channel, *model.AppError) {
	if b != "edge" { // the channel to ai-most's edge orders a card; a direct message to anyone else is what the plugin must never open
		f.srv.personDMs = append(f.srv.personDMs, b)
	}
	return &model.Channel{Id: "dm-" + a + "-" + b, Type: model.ChannelTypeDirect}, nil
}

func (f fakeAPI) GetChannelByNameForTeamName(team, name string, _ bool) (*model.Channel, *model.AppError) {
	if team == "ops" && name == "runs" {
		return &model.Channel{Id: "chan-runs", TeamId: "team1"}, nil
	}
	return nil, model.NewAppError("GetChannelByNameForTeamName", "app.channel.missing", nil, "", http.StatusNotFound)
}

func (f fakeAPI) GetChannel(id string) (*model.Channel, *model.AppError) {
	if f.srv.missing[id] {
		return nil, model.NewAppError("GetChannel", "app.channel.missing", nil, "", http.StatusNotFound)
	}
	return &model.Channel{Id: id, TeamId: "team1"}, nil
}

func (f fakeAPI) GetChannelMember(channelID, userID string) (*model.ChannelMember, *model.AppError) {
	if f.srv.members[channelID][userID] {
		return &model.ChannelMember{ChannelId: channelID, UserId: userID}, nil
	}
	return nil, model.NewAppError("GetChannelMember", "app.channel_member.missing", nil, "", http.StatusNotFound)
}

func (f fakeAPI) LogWarn(msg string, _ ...any)  { f.srv.logs = append(f.srv.logs, msg) }
func (f fakeAPI) LogInfo(msg string, _ ...any)  { f.srv.logs = append(f.srv.logs, msg) }
func (f fakeAPI) LogError(msg string, _ ...any) { f.srv.logs = append(f.srv.logs, msg) }

func (f fakeAPI) ExecuteSlashCommand(args *model.CommandArgs) (*model.CommandResponse, error) {
	if f.srv.slash == nil {
		return nil, nil
	}
	return f.srv.slash(args)
}
