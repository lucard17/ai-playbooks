package main

import (
	"fmt"
	"strings"
)

// The fixed phrases the plugin puts into chat for people, in the language of the plugin setting `Lang` ("ru" by default,
// "en"). One table: a short message id -> {"en", "ru"}, the text a `%` format (as `src/aipb/lang.py` after D27). An unknown
// language gives the default Russian; a missing Russian translation gives the English text, never an error. What stays as it
// is in every language: command lines of a card (they are what the plugin checks a press against), identifiers (run ids,
// playbook names, digests, logins, paths, links), the words a playbook's author wrote, log lines, errors of the API and what
// ai-most itself says.

const defaultLang = "ru"

// chatText is the table of phrases: message id -> English and Russian text.
var chatText = map[string]struct{ en, ru string }{
	// --- shared phrases ---
	"card.read_first":    {"Read what it does first:", "Сначала прочитайте, что он делает:"},
	"card.read_concept":  {"Read the concept first: %s.", "Сначала прочитайте концепт: %s."},
	"card.the_run":       {"The run:", "Run:"},
	"card.the_playbook":  {"The playbook:", "Playbook:"},
	"press.not_taken":    {"That press was not taken: %s", "Подтверждение не принято: %s"},
	"press.act_already":  {"Nothing was changed: that press gave an act already.", "Ничего не изменено: это подтверждение уже дало действие."},
	"term.until":         {" (term %s, until %s)", " (срок %s, до %s)"},
	"step.line":          {"step %s — %s", "шаг %s — %s"},
	"step.variants":      {"the step has variants: %s", "у шага есть варианты: %s"},
	"step.iteration":     {" (iteration %d)", " (итерация %d)"},
	"actors.or":          {" or ", " или "},
	"actors.no_bot":      {" (no bot)", " (нет бота)"},
	"notice.iteration":   {" (iteration %d)", " (итерация %d)"},
	"start.hint":         {"To start a step: `aipb playbook start %s <step>`.", "Запустить шаг: `aipb playbook start %s <step>`."},
	"start.hint_variant": {"To start a step: `aipb playbook start %s <step>` (a step with variants: add `--variant <name> --why \"<reason>\"`).", "Запустить шаг: `aipb playbook start %s <step>` (у шага с вариантами добавьте `--variant <name> --why \"<reason>\"`)."},

	// --- the run watchdog (watchdog.go, D83) ---
	"watchdog.post":              {"Run %s of %s: step %s has had no mark since %s; its deadline (%s) passed %s ago. The approvers are asked on the card below: keep waiting, postpone the question or end the run.", "Run %s из %s: шаг %s без отметки с %s; срок (%s) вышел %s назад. Согласующим задан вопрос на карточке ниже: ждать дальше, отложить вопрос или завершить run."},
	"watchdog.title":             {"Run %s: step %s has gone stale. What now?", "Run %s: шаг %s завис. Что делаем?"},
	"watchdog.text":              {"The step has had no mark for longer than its deadline (%s), passed %s ago. Only a person ends a run: choose to keep waiting, to postpone the question, or to end the run.", "У шага нет отметки дольше срока (%s), срок вышел %s назад. Завершить run может только человек: ждать дальше, отложить вопрос или завершить run."},
	"watchdog.question":          {"Run %s, step %s: keep waiting, postpone or end the run?", "Run %s, шаг %s: ждать, отложить или завершить run?"},
	"watchdog.opt_keep":          {"keep waiting", "ждать дальше"},
	"watchdog.opt_postpone":      {"postpone for %s", "отложить на %s"},
	"watchdog.opt_end":           {"end the run", "завершить run"},
	"watchdog.explain_keep":      {"a new deadline of the same span from now; the question comes back after it", "новый срок той же длины от сейчас; вопрос вернётся после него"},
	"watchdog.explain_postpone":  {"no question for %s; it comes back after that if nothing moved", "без вопроса %s; он вернётся после, если ничего не сдвинется"},
	"watchdog.explain_end":       {"cancels the run, as a person's cancel does", "отменяет run, как отмена человеком"},
	"watchdog.moved_on":          {"The run moved on: the question about step %s is closed.", "Run сдвинулся: вопрос про шаг %s закрыт."},
	"watchdog.kept":              {"@%s keeps waiting at step %s: the question comes back after %s (%s).", "Ожидание продлено (@%s), шаг %s: вопрос вернётся через %s (%s)."},
	"watchdog.postponed":         {"@%s postponed the question about step %s for %s (until %s).", "Вопрос отложен (@%s), шаг %s: на %s (до %s)."},
	"watchdog.loud":              {"Run %s of %s has had no mark at step %s for %s, and %d questions to the approvers had no answer. A person must decide: keep waiting, postpone or end the run.", "У run %s из %s нет отметки на шаге %s уже %s, вопросы согласующим остались без ответа (%d). Нужно решение человека: ждать, отложить или завершить run."},
	"watchdog.nobody":            {"Run %s of %s has had no mark at step %s for %s, and nobody can answer the watchdog: the approvers of the playbook are not among the confirmers of this server. A person must decide.", "У run %s из %s нет отметки на шаге %s уже %s, а ответить сторожу некому: согласующих playbook нет среди подтверждающих этого сервера. Нужно решение человека."},
	"watchdog.press_refused_who": {"%s may not confirm this card: %s", "%s не может подтвердить эту карточку: %s"},

	// --- the go card (gocard.go) ---
	"go.do":           {"start run %s of %s, version %d", "запустить run %s из %s, версия %d"},
	"go.why":          {"@%s asks for run %s of %s (%s).", "@%s просит запустить run %s из %s (%s)."},
	"trigger.autorun": {"autorun", "автозапуск"},
	"trigger.button":  {"button", "кнопка"},
	"go.step1":        {"Press ✅ if this run may start now, ❌ if not.", "Нажмите ✅, если этот run можно начинать сейчас, ❌ — если нет."},
	"go.step2":        {"The plugin checks your press on the server and starts the run, or declines it.", "Плагин проверит подтверждение на сервере и запустит run или отклонит его."},
	"go.step3":        {"The first actor is mentioned in this thread when the run starts.", "Первого исполнителя упомянут в этом треде, когда run начнётся."},
	"go.keeps":        {"Nothing starts before the press; a newer version of the playbook before it makes this card stale and no run starts from it.", "До подтверждения ничего не начнётся; более новая версия playbook до него сделает карточку устаревшей, и run из неё не начнётся."},
	"go.rollback":     {"Nothing to undo before the start; once started the run stops at any step with its stop verb.", "До начала откатывать нечего; после начала run можно остановить на любом шаге командой stop."},

	"go.nobody":           {"Run %s of %s waits for a go, but nobody can press its card: the approvers are not among the confirmers of this server.", "Run %s из %s ждёт «добро», но никто не может нажать кнопку на его карточке: согласующие не входят в подтверждающих этого сервера."},
	"go.not_drawn":        {"The go card could not be drawn: %s. Nothing starts; ask for the run again.", "Карточку «добро» не удалось нарисовать: %s. Ничего не начнётся; попросите run снова."},
	"go.press_refused":    {"A press on the go card of run %s was refused (%s). No more cards are ordered for it.", "Подтверждение на карточке «добро» run %s отклонено (%s). Новые карточки для него не заказываются."},
	"run.queued":          {"Run %s waits for the lock %s: it starts when the run before it is final.", "Run %s ждёт блокировку %s: он начнётся, когда run перед ним станет финальным."},
	"run.declined":        {"Run %s of %s was declined by @%s.", "Run %s из %s отклонён @%s."},
	"go.archived":         {"Run %s was not started: %s is archived and its runs do not begin. Cancel the run: open the run page and press \"Request cancel…\"; or bring the playbook back: open the playbook page and press \"Request restore\", and its go is asked for again. A session: aipb playbook cancel %s --why \"…\" or aipb playbook archive %s off.", "Run %s не запущен: %s в архиве, и новые run в нём не начинаются. Отмените run: откройте страницу run и нажмите «Request cancel…»; или верните playbook: откройте страницу playbook и нажмите «Request restore», и «добро» спросят снова. Из сессии: aipb playbook cancel %s --why \"…\" или aipb playbook archive %s off."},
	"go.stale":            {"Run %s was not started: version %d of %s is in force now, and the agreement it was asked for under is not. Nothing started.", "Run %s не запущен: сейчас действует версия %d из %s, а соглашение, под которым его просили, не действует. Ничего не началось."},
	"go.waits_agreement":  {"Run %s of %s waits for agreement since the request; no go card is ordered until it is current. %s: the person agrees to %s", "Run %s из %s ждёт соглашения с момента запроса; карточка «добро» не заказана, пока соглашение не станет действующим. %s: человек согласует %s"},
	"waits.agreement":     {"the agreement of %s, version %d: %s", "соглашение playbook %s версии %d: %s"},
	"waits.standing":      {"the standing agreement of %s: %s", "постоянное согласие playbook %s: %s"},
	"run.started":         {"Run %s of %s started.", "Run %s из %s запущен."},
	"run.started_go":      {"Run %s of %s started on the go of @%s.", "Run %s из %s запущен по «добро» @%s."},
	"run.ready_head":      {" Ready now:\n- ", " Готовы сейчас:\n- "},
	"promote.archived":    {"Run %s waited for the lock %s, but %s is archived and its runs do not begin: it waits. Cancel it: open the run page and press \"Request cancel…\"; or bring the playbook back: open the playbook page and press \"Request restore\". A session: aipb playbook cancel %s --why \"…\" or aipb playbook archive %s off.", "Run %s ждал блокировку %s, но %s в архиве, и новые run в нём не начинаются: он ждёт. Отмените его: откройте страницу run и нажмите «Request cancel…»; или верните playbook: откройте страницу playbook и нажмите «Request restore». Из сессии: aipb playbook cancel %s --why \"…\" или aipb playbook archive %s off."},
	"promote.stale":       {"Run %s waited for the lock %s, but its agreement is no longer current: it waits for agreement again.", "Run %s ждал блокировку %s, но его соглашение больше не действует: он снова ждёт соглашения."},
	"run.declined_reason": {"Run %s of %s was declined: %s", "Run %s из %s отклонён: %s"},
	"go.quiet":            {"Run %s waits for the morning: its go card is held until the end of the quiet hours, %s (nobody is woken at night; a playbook that allows it says `Night: go`).", "Run %s ждёт утра: карточка «добро» отложена до конца тихих часов, %s (ночью никого не будят; playbook, которому это можно, пишет `Night: go`)."},
	"run.lapsed_reason":   {"Run %s of %s lapsed: %s.", "Run %s из %s истёк: %s."},
	"lapse.no_card":       {"its go card could not be ordered for a day", "его карточку «добро» не удалось заказать за сутки"},

	// --- the agreement card of a version from git (gitagree.go) ---
	"agree.do":        {"agree to playbook %s, version %d", "согласовать playbook %s, версия %d"},
	"agree.why":       {"Version %d of %s was read from git, commit %s. Read the playbook first: %s", "Версия %d из %s прочитана из git, коммит %s. Сначала прочитайте playbook: %s"},
	"agree.step1":     {"Read the playbook on its page: every step with who does it, and every script in full.", "Прочитайте playbook на его странице: все шаги, кто что делает, и все скрипты целиком."},
	"agree.step2":     {"Press ✅ if this version may run, ❌ if not.", "Нажмите ✅, если эту версию можно запускать, ❌ — если нет."},
	"agree.step3":     {"The plugin checks your press on the server and records the agreement.", "Плагин проверит подтверждение на сервере и запишет согласие."},
	"agree.keeps":     {"A run under way stays on the version it began on, and its marks are refused until the owner decides, because this version ends the agreement of the one before; nothing starts without a go card of its own.", "Идущий run остаётся на версии, на которой начался, а его отметки отклоняются, пока владелец не решит: эта версия отменяет согласие предыдущей; без своей карточки «добро» ничего не начнётся."},
	"agree.rollback":  {"Merge a change that undoes this version in the repository: it becomes the next version and asks again.", "Влейте в репозиторий правку, отменяющую эту версию: она станет следующей версией и спросит снова."},
	"agree.head_post": {"Playbook **%s**, version %d, was read from git (commit %s). Its page: %s", "Playbook **%s**, версия %d, прочитан из git (коммит %s). Его страница: %s"},
	"agree.declined":  {"Version %d of %s was declined by @%s. A later commit asks again.", "Версия %d из %s отклонена @%s. Следующий коммит спросит снова."},
	"agree.agreed":    {"Version %d of %s is agreed by @%s.", "Версия %d из %s согласована @%s."},
	"agree.mode_flexible": {"Mode: flexible — explanations (say, note) and the choice of a step's variant may change without a new agreement; the object, the operations and the criteria are agreed as written.",
		"Режим: гибкий — пояснения (say, note) и выбор варианта шага могут измениться без нового согласия; объект, операции и критерии согласованы как написано."},
	"publish.same_contract": {"Version %d of %s was published with the same contract: only the explanations changed.",
		"Версия %d playbook %s опубликована с тем же контрактом: изменились только пояснения."},
	"publish.same_frame": {"Version %d of %s was published with the same frame: the frame is agreed and only step revisions inside it changed.",
		"Версия %d playbook %s опубликована с той же рамкой: рамка согласована, изменились только правки шагов внутри неё."},
	"draft.card_intro":     {"Mode: draft — the frame is agreed; step revisions inside the frame need no further press.", "Режим: черновик — согласована рамка; правки шагов внутри рамки не требуют нового нажатия."},
	"draft.start_hint":     {"Author %s: write the step and start it with its text: `aipb playbook start %s <step>`.", "Автор %s: напишите шаг и запустите его с его текстом: `aipb playbook start %s <step>`."},
	"draft.card_frame":     {"Author: %s; Performers: %s", "Автор: %s; исполнители: %s"},
	"draft.card_allow":     {"Allowed: %s", "Разрешено: %s"},
	"draft.card_once":      {"One-time: %s", "Однократно: %s"},
	"draft.card_once_rule": {"check spends no permit; reserve is taken on launch; an unknown result blocks a repeat until reconciled", "проверка не тратит пропуск; пропуск берётся при старте; неизвестный исход блокирует повтор до разбора"},
	"draft.card_require":   {"Require: %s", "Требуется: %s"},
	"draft.card_must":      {"Must: %s", "Критерии: %s"},
	"draft.card_order":     {"Order: %s", "Порядок: %s"},
	"draft.card_attempts":  {"Attempts: %s", "Попыток: %s"},

	// --- the re-agreement card (reagree.go) ---
	"reagree.do":              {"agree to run %s of %s, version %d", "согласовать run %s из %s, версию %d"},
	"reagree.why_same":        {"Version %d of %s is in force now. Run %s began on version %d; the steps done or in hand are the same (%s). Press ✅ to move the run to version %d.", "Сейчас действует версия %d из %s. Run %s начался на версии %d; выполненные и текущие шаги те же (%s). Нажмите ✅, чтобы перевести run на версию %d."},
	"reagree.keeps":           {"The marks of the steps whose fingerprint is the same stay; a Confirm step asks its go again; the run's go and its Lock stay.", "Отметки шагов с тем же отпечатком остаются; шаг Confirm снова спросит «добро»; «добро» run и его блокировка остаются."},
	"reagree.step3":           {"The plugin checks your press on the server and moves the run; its marks stay.", "Плагин проверит подтверждение на сервере и переведёт run; его отметки остаются."},
	"reagree.part_kept":       {"the steps %s are the same and keep their marks", "шаги %s те же и сохраняют отметки"},
	"reagree.part_changed":    {"the changed steps %s will be done again under version %d", "изменённые шаги %s будут сделаны заново на версии %d"},
	"reagree.why_mixed":       {"Version %d of %s is in force now. Run %s began on version %d; %s. Press ✅ to move the run to version %d.", "Сейчас действует версия %d из %s. Run %s начался на версии %d; %s. Нажмите ✅, чтобы перевести run на версию %d."},
	"reagree.keeps_changed":   {"The marks of the same steps stay; a changed step returns to wait and is done again; a Confirm step asks its go again; the run's go and its Lock stay.", "Отметки тех же шагов остаются; изменённый шаг снова ждёт и делается заново; шаг Confirm снова спросит «добро»; «добро» run и его блокировка остаются."},
	"reagree.step3_changed":   {"The plugin checks your press on the server and moves the run; the marks of the same steps stay.", "Плагин проверит подтверждение на сервере и переведёт run; отметки тех же шагов остаются."},
	"reagree.step1":           {"Read version %d of the playbook on its page.", "Прочитайте версию %d playbook на его странице."},
	"reagree.step2":           {"Press ✅ if the run may move to this version, ❌ if not.", "Нажмите ✅, если run можно перевести на эту версию, ❌ — если нет."},
	"reagree.rollback":        {"❌, or no press, leaves the run on its version: it takes no marks and a new run is needed for the new version.", "❌ или отсутствие подтверждения оставляет run на его версии: он не получает отметок, а для новой версии нужен новый run."},
	"reagree.diff_head":       {"Run %s of %s: version %d changes the steps done or in hand", "Run %s из %s: версия %d меняет выполненные или текущие шаги"},
	"reagree.diff_tail":       {"\n… read version %d on its page.", "\n… прочитайте версию %d на его странице."},
	"reagree.diff_tail_link":  {"\n… read version %d on its page: %s", "\n… прочитайте версию %d на его странице: %s"},
	"reagree.diff_same":       {"\n- proved again: %s", "\n- проверяется заново: %s"},
	"reagree.why_step":        {"the step's text changed", "текст шага изменился"},
	"reagree.why_value":       {"a value it reads changed", "изменилось значение, которое он читает"},
	"reagree.why_file":        {"a file its text names changed", "изменился файл, имя которого есть в его тексте"},
	"reagree.why_ancestor":    {"a step it rests on changed", "изменился шаг, на который он опирается"},
	"reagree.already_digest":  {"Nothing to agree: run %s is already on version %d.", "Нечего согласовывать: run %s уже на версии %d."},
	"reagree.already_version": {"Nothing to agree: run %s is on version %d already.", "Нечего согласовывать: run %s уже на версии %d."},
	"reagree.already_phase":   {"Nothing to agree: run %s is %s.", "Нечего согласовывать: run %s в состоянии %s."},
	"reagree.force_now":       {"Version %d of %s is in force now: this card was for version %d. The run stays on version %d.", "Сейчас действует версия %d из %s: эта карточка была для версии %d. Run остаётся на версии %d."},
	"reagree.not_content":     {"Nothing to agree: version %d of %s is not the content this card was for.", "Нечего согласовывать: версия %d из %s — не то содержимое, для которого была карточка."},
	"reagree.declined":        {"Run %s stays on version %d: agreeing to move it to version %d was declined by @%s. A new run is needed for version %d.", "Run %s остаётся на версии %d: перевод на версию %d отклонён @%s. Для версии %d нужен новый run."},
	"reagree.no_fit":          {"Nothing to agree: the run does not fit version %d: %s.", "Нечего согласовывать: run не подходит к версии %d: %s."},
	"reagree.no_fit_error":    {"Nothing to agree: the run could not be checked against version %d: %s.", "Нечего согласовывать: run не удалось проверить по версии %d: %s."},
	"reagree.moved":           {"Run %s of %s moves to version %d, agreed by @%s.", "Run %s из %s переходит на версию %d, согласовано @%s."},
	"reagree.said_head":       {"Run %s of %s was re-agreed to version %d by @%s: the steps done or in hand are the same", "Run %s из %s пересогласован на версию %d @%s: выполненные или текущие шаги те же"},
	"reagree.said_changed":    {"; the changed steps %s are done again", "; изменённые шаги %s делаются заново"},
	"reagree.said_goes":       {"; the run goes on", "; run продолжается"},
	"reagree.said_from":       {" from step %s", " с шага %s"},
	"reagree.no_right": {"Run %s stays on version %d: it has no current right for version %d (a new standing agreement or a new grant of the new digest is needed).",
		"Run %s остаётся на версии %d: у него нет действующего права для версии %d (нужно новое постоянное согласие или новое право нового дайджеста)."},
	"right.to_give": {"The way forward: a new standing agreement (`aipb playbook autorun-ask %s`) or a new grant of role %s covering %s of the new digest (`aipb playbook grant-ask --role %s ...`), then a re-agreement or a new run.",
		"Выход: новое постоянное согласие (`aipb playbook autorun-ask %s`) или новое право роли %s на %s нового дайджеста (`aipb playbook grant-ask --role %s …`), затем пересогласование или новый run."},

	// --- the standing agreement (standing.go, standingcard.go, autorun.go) ---
	"standing.do_on":                 {"give the standing agreement to playbook %s", "выдать постоянное согласие playbook %s"},
	"standing.do_off":                {"withdraw the standing agreement of playbook %s", "отозвать постоянное согласие playbook %s"},
	"standing.step1":                 {"Read the concept on its page: its text, the files it includes, the files beside it and the bounds of its autorun block.", "Откройте страницу концепта и прочитайте: сам текст, подключаемые файлы, файлы рядом и границы блока autorun."},
	"standing.step2":                 {"Press ✅ if a run of these roles may begin after the go of an approver; press ❌ if not.", "Нажмите ✅, если такой run может начаться после «добро» согласующего; ❌ — если нет."},
	"standing.step2_nogo":            {"Press ✅ if a run of these roles may begin by itself, without a go card; press ❌ if not.", "Нажмите ✅, если такой run может начаться сам, без карточки «добро»; ❌ — если нет."},
	"standing.step3":                 {"The plugin checks your press on the server and keeps the agreement until the concept, an included file or a file beside it changes.", "Плагин проверит ваше нажатие на сервере и сохранит согласие, пока не изменится концепт, подключаемый файл или файл рядом."},
	"standing.roles":                 {"Roles that may ask for a run: %s.", "Роли, которые могут просить run: %s."},
	"standing.limit":                 {" Limit: %s.", " Ограничение: %s."},
	"standing.limit_none":            {" No limit.", " Без ограничения."},
	"standing.gives_nogo":            {" A run of these roles begins by itself, without a go card.", " Run этих ролей начнётся сам, без карточки «добро»."},
	"standing.gives_go":              {" Every run still waits for the go of an approver.", " Каждый run по-прежнему ждёт «добро» согласующего."},
	"standing.gives_tail":            {" A person's step still waits for the person; the agreement ends by itself when its term ends or when the concept, an include or a file changes, and a run then stands.", " Шаг человека по-прежнему ждёт человека; согласие заканчивается само по истечении срока или при изменении концепта, включаемого файла или файла рядом, и run тогда встаёт."},
	"standing.starts":                {"Starts on its own only when: %s — held for %s, seen within %s, and no other start on its own for %s.", "Начинается сам, только когда: %s — удерживается %s, замечено в пределах %s, и без других самостоятельных стартов %s."},
	"standing.keeps":                 {"every run still waits for the go of an approver; a person's step still waits for the person", "каждый run по-прежнему ждёт «добро» согласующего; шаг человека — человека"},
	"standing.keeps_nogo":            {"a run of %s begins by itself, without a go card; a person's step still waits for the person", "run роли %s начнётся сам, без карточки «добро»; шаг человека по-прежнему ждёт человека"},
	"standing.keeps_nogo_many":       {"a run of %s begins by itself, without a go card; a person's step still waits for the person", "run ролей %s начнётся сам, без карточки «добро»; шаг человека по-прежнему ждёт человека"},
	"standing.rollback":              {"«Request withdraw» on its page, or for an agent aipb playbook autorun-ask %s off; an edit of the concept withdraws it by itself", "«Request withdraw» на его странице или, для агента, aipb playbook autorun-ask %s off; правка концепта отзывает его сама"},
	"standing.plugin_page":           {"the plugin's page", "страница плагина"},
	"standing.ask_question":          {"Give the standing agreement to %s? Choose how long it stands.", "Выдать постоянное согласие playbook %s? Выберите, сколько оно действует."},
	"standing.ask_title":             {"For how long may %s run on its own?", "На сколько playbook %s может запускаться сам?"},
	"standing.withdraw_question":     {"Withdraw the standing agreement of %s?", "Отозвать постоянное согласие playbook %s?"},
	"standing.withdraw_given":        {"The standing agreement of %s was given by @%s at %s", "Постоянное согласие playbook %s выдал @%s, время %s"},
	"standing.withdraw_effects":      {"If it is withdrawn, runs under it stand at the next mark and no new run starts until a person gives it again. If it is kept, it stays as given.", "Если его отозвать — run под ним встанет на следующей отметке, и новый run не начнётся, пока человек не выдаст согласие снова. Если оставить — оно остаётся как выдано."},
	"standing.withdraw_keep":         {"keep the agreement", "оставить согласие"},
	"standing.withdraw_now":          {"withdraw the agreement now", "отозвать согласие сейчас"},
	"standing.withdraw_explain_keep": {"it stays as given; runs inside its bounds may start on their own", "остаётся как выдано; run в его границах может начаться сам"},
	"standing.withdraw_explain_now":  {"runs under it stand at the next mark and no new run starts until a person gives it again", "run под ним встанет на следующей отметке, и новый run не начнётся, пока человек не выдаст согласие снова"},
	"standing.changed":               {"The concept changed — order the card again.", "Концепт изменился — закажите карточку снова."},
	"standing.kept":                  {"The standing agreement of %s is kept by @%s.", "Постоянное согласие playbook %s оставлено @%s."},
	"standing.given_already":         {"Nothing was changed: the standing agreement of %s is given already.", "Ничего не изменено: постоянное согласие playbook %s уже выдано."},
	"standing.press_refused_who":     {"%s may not confirm this card: %s", "%s не может подтвердить эту карточку: %s"},
	"grant.press_refused_who":        {"%s may not confirm this card: %s", "%s не может подтвердить эту карточку: %s"},
	"standing.not_stored":            {"The standing agreement of %s could not be stored.", "Не удалось сохранить постоянное согласие playbook %s."},
	"standing.not_active":            {"Nothing was changed: the standing agreement of %s is not active.", "Ничего не изменено: постоянное согласие playbook %s не действует."},
	"standing.withdrawn":             {"The standing agreement of %s was withdrawn by @%s.", "Постоянное согласие playbook %s отозвано @%s."},
	"standing.given":                 {"The standing agreement #%d of %s is given by @%s", "Постоянное согласие #%d playbook %s выдано @%s"},
	"standing.how_withdraw":          {" To withdraw it: «Request withdraw» on its page (the link below), or, for an agent, `aipb playbook autorun-ask %s off`.", " Чтобы отозвать: «Request withdraw» на его странице (ссылка ниже) или, для агента, `aipb playbook autorun-ask %s off`."},
	"standing.may_now":               {"%[1]s may ask for runs of %[2]s now.", "%[2]s: просить run теперь может %[1]s."},
	"standing.may_not":               {"%[1]s may no longer ask for runs of %[2]s.", "%[2]s: просить run больше не может %[1]s."},
	"standing.may_now_many":          {"%[1]s may ask for runs of %[2]s now.", "%[2]s: просить run теперь могут %[1]s."},
	"standing.may_not_many":          {"%[1]s may no longer ask for runs of %[2]s.", "%[2]s: просить run больше не могут %[1]s."},
	"standing.withdrawn_by_edit":     {"The standing agreement of %s was withdrawn: the concept, an include or a file changed in version %d.", "Постоянное согласие playbook %s отозвано: в версии %d изменился концепт, включаемый файл или файл рядом."},
	"standing.reask_card":            {" The new card for version %d is above: %s", " Новая карточка версии %d — выше: %s"},
	"standing.reask_card_nolink":     {" The new card for version %d is above.", " Новая карточка версии %d — выше."},
	"standing.reask_taken_post":      {" A card for this playbook was just ordered by another call: the open card is the one `aipb playbook autorun-ask %s` gives back — check the thread.", " Карточка этого playbook только что заказана другим вызовом: открытая карточка — та, которую вернёт `aipb playbook autorun-ask %s`; загляните в тред."},
	"standing.reask_diff":            {" The diff from the agreed version %d: %s", " Отличия от согласованной версии %d: %s"},
	"standing.reask_again":           {"The concept changed again (version %d): the earlier card is closed.", "Концепт изменился снова (версия %d): прежняя карточка закрыта."},
	"standing.reask_no_card":         {" No card was ordered: %s. Run `aipb playbook autorun-ask %s` once that is fixed.", " Карточка не заказана: %s. Когда это исправлено, запустите `aipb playbook autorun-ask %s`."},
	"standing.no_card_nobody":        {"nobody can press it: the approvers are not among the confirmers of this server", "некому нажать: согласующие не входят в Confirmers этого сервера"},
	"standing.no_card_no_block":      {"there is no autorun: block any more", "блока autorun: больше нет"},
	"standing.no_card_block":         {"the autorun: block cannot be read: %s", "блок autorun: не читается: %s"},
	"standing.reask_reminder":        {"the card of the standing agreement of %s (version %d) is still waiting for a press: a person's press gives the agreement of this version, and no run starts under it before the press.", "карточка постоянного согласия playbook %s (версия %d) всё ещё ждёт нажатия: согласие этой версии выдаёт нажатие человека, и до него ни один run по нему не начнётся."},

	// --- the grant (grants.go) ---
	"grant.do":                    {"give role %s the right to run playbooks %s:%s for %s", "дать роли %s право запускать playbook %s:%s на срок %s"},
	"grant.withdraw_do":           {"withdraw the right of role %s to run playbooks %s:%s (#%d)", "отозвать право роли %s запускать playbook %s:%s (#%d)"},
	"grant.set_more":              {"… and %d more", "… и ещё %d"},
	"grant.gives":                 {"Role %s may start runs of these playbooks on its own, inside each playbook's own autorun: bounds. A person's step still waits for the person; the right ends by itself when its term ends, and a run then stands; an edit of a playbook takes it out of the set.", "Роль %s может сама запускать эти playbook в границах autorun каждого. Шаг человека по-прежнему ждёт человека; право заканчивается само по истечении срока, и run тогда встаёт; правка playbook исключает его из набора."},
	"grant.gives_set":             {" Playbooks in the set (%d) of %s:%s: %s.", " Playbook в наборе (%d) для %s:%s: %s."},
	"grant.gives_go":              {" Every run of the set still waits for the go of an approver.", " Каждый run набора по-прежнему ждёт «добро» согласующего."},
	"grant.gives_nogo":            {" A run of %s begins by itself, without a go card; every other run waits for the go of an approver.", " Run playbook %s начнётся сам, без карточки «добро»; остальные run ждут «добро» согласующего."},
	"grant.gives_allnogo":         {" Every run of the set begins by itself, without a go card.", " Каждый run набора начнётся сам, без карточки «добро»."},
	"grant.nogo_list":             {" Without a go card: %s.", " Без карточки «добро»: %s."},
	"list.and_more":               {" and %d more", " и ещё %d"},
	"list.n_playbooks":            {"%d playbooks", "%d playbook-ов"},
	"grant.confirm_why":           {"Role %s may start runs of these playbooks on its own, inside each playbook's own autorun: bounds. Term %s. Set of %d: %s.", "Роль %s может сама запускать эти playbook в границах autorun каждого. Срок %s. Набор из %d: %s."},
	"grant.step1":                 {"Read the playbooks of the set first: press ✅ if role %s may run them on its own for %s; press ❌ if not.", "Сначала прочитайте playbook набора: нажмите ✅, если роль %s может запускать их сама на срок %s; ❌ — если нет."},
	"grant.step2":                 {"The plugin checks your press on the server and keeps the right for the term; the thread says how to withdraw it.", "Плагин проверит подтверждение на сервере и сохранит право на срок; в этом же треде будет сказано, как его отозвать."},
	"grant.step3":                 {"The right ends by itself when its term ends, and a run then stands; an edit of a playbook takes it out of the set.", "Право заканчивается само по истечении срока, и run тогда встаёт; правка playbook исключает его из набора."},
	"grant.flexible_mark":         {" — flexible", " — гибкий"},
	"grant.draft_mark":            {" — draft", " — черновик"},
	"grant.gives_draft":           {" A draft playbook (marked — draft) agrees its frame: a step revision inside the frame keeps the grant; an edit of the frame withdraws the grant for the whole set.", " Playbook-черновик (помечен «черновик») согласует рамку: правка шага внутри рамки оставляет право; правка рамки отзывает право для всего набора."},
	"grant.gives_flexible":        {" Flexible playbooks are marked — flexible: an allowed edit (explanations, and a variant choice when variants exist) keeps the grant; an edit of a flexible playbook's contract withdraws the grant for the whole set, and a strict playbook withdraws it at any edit.", " Гибкие playbook помечены «гибкий»: допустимая правка (пояснения и, когда есть варианты, выбор варианта) оставляет право; правка контракта гибкого playbook отзывает право для всего набора, а строгий playbook отзывает его при любой правке."},
	"grant.step_flexible1":        {"Flexible playbooks (marked — flexible) may take an allowed edit (explanations, a variant choice) and the grant stays.", "Гибкие playbook (помечены «гибкий») могут получить допустимую правку (пояснения, выбор варианта) — право остаётся."},
	"grant.step_flexible2":        {"An edit of a flexible playbook's contract withdraws the grant for the whole set; a strict playbook withdraws it at any edit.", "Правка контракта гибкого playbook отзывает право для всего набора; строгий playbook отзывает его при любой правке."},
	"grant.keeps":                 {"every run of the set still waits for the go of an approver; a person's step still waits for the person", "каждый run набора по-прежнему ждёт «добро» согласующего; шаг человека — человека"},
	"grant.keeps_nogo":            {"a run of %s begins by itself, without a go card; every other run waits for the go of an approver; a person's step still waits for the person", "run playbook %s начнётся сам, без карточки «добро»; остальные run ждут «добро» согласующего; шаг человека по-прежнему ждёт человека"},
	"grant.keeps_allnogo":         {"every run of the set begins by itself, without a go card; a person's step still waits for the person", "каждый run набора начнётся сам, без карточки «добро»; шаг человека по-прежнему ждёт человека"},
	"grant.rollback":              {"«Request withdraw» on the right's page once it is given; the right also ends by itself when its term ends", "«Request withdraw» на странице права, когда оно выдано; право также заканчивается само по истечении срока"},
	"grant.ask_question":          {"Give role %s the right to run playbooks %s:%s? Choose how long it stands.", "Дать роли %s право запускать playbook %s:%s? Выберите срок."},
	"grant.ask_title":             {"For how long may role %s run the playbooks of %s:%s on its own?", "На сколько роль %s может сама запускать playbook из %s:%s?"},
	"grant.withdraw_question":     {"Withdraw the grant of role %s for %s:%s?", "Отозвать право роли %s для %s:%s?"},
	"grant.withdraw_given":        {"Role %s was given the right by @%s at %s", "Роль %s получила право от @%s, время %s"},
	"grant.withdraw_set":          {". Playbooks in the set (%d) of %s:%s: %s.", ". Playbook в наборе (%d) для %s:%s: %s."},
	"grant.withdraw_effects":      {" If it is withdrawn, the role loses the right at once; runs under it stand at the next mark and no new run starts until a person gives it again. If it is kept, the role keeps the right until the term ends.", " Если его отозвать — роль теряет право сразу; run под ним встанет на следующей отметке, и новый run не начнётся, пока человек не выдаст право снова. Если оставить — роль сохраняет право до конца срока."},
	"grant.withdraw_keep":         {"keep the grant", "оставить право"},
	"grant.withdraw_now":          {"withdraw the grant now", "отозвать право сейчас"},
	"grant.withdraw_explain_keep": {"the role keeps the right until the term ends", "роль сохраняет право до конца срока"},
	"grant.withdraw_explain_now":  {"the role loses the right at once; runs under it stand at the next mark", "роль теряет право сразу; run под ним встанет на следующей отметке"},
	"grant.set_changed":           {"The set of playbooks changed — order the card again.", "Набор playbook изменился — закажите карточку снова."},
	"grant.kept":                  {"The right of role %s to run playbooks %s:%s (#%d) is kept by @%s.", "Право роли %s запускать playbook %s:%s (#%d) оставлено @%s."},
	"grant.already":               {"Nothing was changed: the role %s has a grant for %s:%s already.", "Ничего не изменено: у роли %s уже есть право на %s:%s."},
	"grant.not_stored":            {"The grant could not be stored.", "Не удалось сохранить право."},
	"grant.given":                 {"The right of role %s to run playbooks %s:%s (#%d) is given by @%s", "Право роли %s запускать playbook %s:%s (#%d) выдано @%s"},
	"grant.not_found":             {"Nothing was changed: the grant was not found.", "Ничего не изменено: право не найдено."},
	"grant.not_active":            {"Nothing was changed: the right #%d is not active.", "Ничего не изменено: право #%d не действует."},
	"grant.could_not_withdraw":    {"The grant #%d could not be withdrawn.", "Право #%d не удалось отозвать."},
	"grant.withdrawn_by_edit":     {"The right of role %s to run playbooks %s:%s (#%d) was withdrawn: playbook %s was edited. A new right needs a new card.", "Право роли %s запускать playbook %s:%s (#%d) отозвано: playbook %s изменён. Новое право выдаётся новой карточкой."},
	"grant.how_withdraw":          {" To withdraw it: «Request withdraw» on its page (the link below), or, for the role's bot, `aipb playbook grant-ask --off %d --thread %s`.", " Чтобы отозвать: «Request withdraw» на его странице (ссылка ниже) или, для бота роли, `aipb playbook grant-ask --off %d --thread %s`."},
	"grant.may_now":               {"%[1]s may ask for runs of playbooks %[2]s:%[3]s now.", "Playbook %[2]s:%[3]s: просить run теперь может %[1]s."},
	"grant.may_not":               {"%[1]s may no longer ask for runs of playbooks %[2]s:%[3]s.", "Playbook %[2]s:%[3]s: просить run больше не может %[1]s."},
	"grant.withdrawn":             {"The right of role %s to run playbooks %s:%s (#%d) was withdrawn by @%s.", "Право роли %s запускать playbook %s:%s (#%d) отозвано @%s."},
	"term.meaning_ends":           {"ends by itself in %s", "закончится само через %s"},
	"term.meaning_whole":          {"the whole term in the playbook text", "весь срок из текста playbook"},

	// --- the stand card and the clocks (clocktick.go, clockrules.go) ---
	"stand.do_loop":             {"give loop %s of run %s more passes", "дать циклу %s run %s ещё проходов"},
	"stand.do_continue":         {"continue run %s at step %s after %s", "продолжить run %s на шаге %s, причина: %s"},
	"cause.window":              {"window", "окно"},
	"cause.loop":                {"loop", "цикл"},
	"cause.ready":               {"ready", "шаг ждёт"},
	"cause.holder":              {"holder", "держатель"},
	"stand.press_yes":           {"Press ✅ to wait for the step once more, ❌ to stop the run.", "Нажмите ✅, чтобы подождать шаг ещё раз, ❌ — чтобы остановить run."},
	"stand.press_window":        {"Press ✅ to run the step now, outside its window; ❌ to stop the run.", "Нажмите ✅, чтобы выполнить шаг сейчас, вне его окна; ❌ — чтобы остановить run."},
	"stand.press_loop":          {"Press ✅ to give it more passes, ❌ to stop the run.", "Нажмите ✅, чтобы дать ещё проходов, ❌ — чтобы остановить run."},
	"stand.checks":              {"The plugin checks your press on the server.", "Плагин проверит подтверждение на сервере."},
	"stand.window_ask_new":      {"For a new window ask for a new run (a window never moves under a running playbook) and stop this one.", "Для нового окна попросите новый run (окно никогда не сдвигается у идущего playbook) и остановите этот."},
	"stand.why_ready":           {"Run %s of %s stands at step %s: nobody answered.", "Run %s из %s встал на шаге %s: никто не ответил."},
	"stand.why_window":          {"Run %s of %s stands: the window of step %s passed. Run it now, set a new window (a new run) or stop it.", "Run %s из %s встал: окно шага %s прошло. Запустите его сейчас, назначьте новое окно (новый run) или остановите."},
	"stand.why_loop":            {"Run %s of %s stands: the loop of step %s reached max: %d passes and waits for a person. Give it more passes or stop the run.", "Run %s из %s встал: цикл шага %s достиг предела: %d проходов и ждёт человека. Дайте ещё проходов или остановите run."},
	"stand.keeps":               {"Nothing moves before the press; the run keeps its lock while it stands.", "До подтверждения ничего не двигается; run сохраняет блокировку, пока стоит."},
	"stand.rollback":            {"A stopped run does not start again; ask for a new one.", "Остановленный run больше не начинается; попросите новый."},
	"stand.nobody":              {"Run %s of %s stands, but nobody can press its card: the approvers are not among the confirmers of this server.", "Run %s из %s встал, но никто не может нажать кнопку на его карточке: согласующие не входят в подтверждающих этого сервера."},
	"stand.press_refused":       {"That press on the card was not taken: %s", "Подтверждение не принято: %s"},
	"card.expired":              {"the card has expired — it lived %s", "карточка истекла — она жила %s"},
	"stand.stopped":             {"Run %s was stopped by @%s from the card.", "Run %s остановлен @%s с карточки."},
	"stand.goes_on":             {"Run %s goes on by the decision of @%s.", "Run %s продолжается по решению @%s."},
	"run.stands":                {"Run %s stands: %s.", "Run %s встал: %s."},
	"stand.why_window_passed":   {"the window of step %s passed", "окно шага %s прошло"},
	"stand.why_loop_reached":    {"the loop of step %s reached max: %d passes and waits for a person", "цикл шага %s достиг предела: %d проходов и ждёт человека"},
	"stand.why_not_started":     {"nobody started step %s", "никто не начал шаг %s"},
	"stand.why_holder":          {"the holder of step %s did not answer", "держатель шага %s не ответил"},
	"clock.go_remind":           {"%s — the go card of run %s of %s still waits for a press.", "%s — карточка «добро» run %s из %s всё ещё ждёт подтверждения."},
	"clock.go_lapsed":           {"Run %s of %s lapsed: nobody pressed its go within %s.", "Run %s из %s истёк: никто не подтвердил «добро» за %s."},
	"clock.overdue":             {"Run %s of %s: step %s is past its within (%s); %s holds it.", "Run %s из %s: шаг %s вышел за срок (%s); его держит %s."},
	"clock.nudge_holder_person": {"Run %s still holds you on step %s: say where it stands (done, fail or stop).", "Run %s всё ещё держит вас на шаге %s: скажите, где он (done, fail или stop)."},
	"clock.nudge_holder":        {"%s — run %s still holds step %s: say where it stands (done, fail or stop).", "%s — run %s всё ещё держит шаг %s: скажите, где он (done, fail или stop)."},
	"clock.nudge_person":        {"Run %s waits for you at step %s.", "Run %s ждёт вас на шаге %s."},
	"clock.nudge":               {"Run %s still waits for %s to start step %s.", "Run %s всё ещё ждёт %s, чтобы начать шаг %s."},
	"clock.ready":               {"Run %s of %s — ready now:\n- %s\n%s", "Run %s из %s — готовы сейчас:\n- %s\n%s"},

	// --- the cards that cancel, archive and restore (orders.go, lifecycle.go) ---
	"order.cancel_do":                 {"cancel run %s", "отменить run %s"},
	"order.cancel_why":                {"@%s asks to cancel run %s of %s: %s", "@%s просит отменить run %s из %s: %s"},
	"order.cancel_step1":              {"Press ✅ if this run must end now, ❌ if not.", "Нажмите ✅, если run нужно закончить сейчас, ❌ — если нет."},
	"order.cancel_step2":              {"The plugin checks your press on the server and puts the run in the final state cancelled, with your name and this reason.", "Плагин проверит подтверждение на сервере и переведёт run в финальное состояние cancelled с вашим именем и этой причиной."},
	"order.cancel_keeps":              {"The run's history, its marks and its page stay; a cancel is final.", "История run, его отметки и страница остаются; отмена окончательна."},
	"order.cancel_rollback":           {"None: a cancelled run cannot be resumed; ask for a new run.", "Нет: отменённый run нельзя продолжить; попросите новый."},
	"order.cancel_batch_do":           {"cancel %d stale runs (batch %s)", "отменить %d устаревших run (пачка %s)"},
	"order.cancel_batch_why":          {"@%s asks to cancel %d runs that have had no line for a long time: %s", "@%s просит отменить %d run, от которых давно нет строк: %s"},
	"order.cancel_batch_step1":        {"Press ✅ if all of these runs must end now, ❌ if not.", "Нажмите ✅, если все эти run нужно закончить сейчас, ❌ — если нет."},
	"order.cancel_batch_step2":        {"The plugin checks your press on the server and cancels each of these runs that is not over, with your name and this reason; a run that ended before the press is skipped.", "Плагин проверит подтверждение на сервере и отменит каждый из этих run, который ещё не окончен, с вашим именем и этой причиной; run, окончившийся до нажатия, пропускается."},
	"order.cancel_batch_runs":         {"Runs: %s", "Run из пачки: %s"},
	"order.cancel_batch_more":         {"… and %d more (all are in the command below)", "… и ещё %d (все — в команде ниже)"},
	"order.cancel_batch_keeps":        {"The history, the marks and the page of each run stay; a cancel is final.", "История, отметки и страница каждого run остаются; отмена окончательна."},
	"order.cancel_batch_rollback":     {"None: a cancelled run cannot be resumed; ask for new runs.", "Нет: отменённый run нельзя продолжить; попросите новые."},
	"order.done_cancel_batch":         {"Cancelled by @%s: %d runs (%s).", "Отменил @%s: %d run (%s)."},
	"order.done_cancel_batch_skipped": {" Skipped, they were over already or moving again: %s.", " Пропущены, они уже окончены или снова движутся: %s."},
	"order.archive_do_on":             {"archive playbook %s", "архивировать playbook %s"},
	"order.archive_do_off":            {"bring playbook %s back from the archive", "вернуть playbook %s из архива"},
	"order.archive_batch_do_on":       {"archive %d playbooks, batch %s", "архивировать playbook: %d, пачка %s"},
	"order.archive_batch_do_off":      {"bring %d playbooks back from the archive, batch %s", "вернуть из архива playbook: %d, пачка %s"},
	"order.archive_batch_do_one_on":   {"archive 1 playbook, batch %s", "архивировать playbook: 1, пачка %s"},
	"order.archive_batch_do_one_off":  {"bring 1 playbook back from the archive, batch %s", "вернуть из архива playbook: 1, пачка %s"},
	"order.archive_what_on":           {"archive", "архивировать"},
	"order.archive_what_off":          {"bring back from the archive", "вернуть из архива"},
	"order.archive_ask_post":          {"@%s asks to %s the playbook **%s**.", "@%s просит %s playbook **%s**."},
	"order.archive_why":               {"@%s asks to %s the playbook %s.", "@%s просит %s playbook %s."},
	"order.archive_step1":             {"Press ✅ if this must be done, ❌ if not.", "Нажмите ✅, если это нужно сделать, ❌ — если нет."},
	"order.archive_step2":             {"The plugin checks your press on the server and changes the state of the playbook.", "Плагин проверит подтверждение на сервере и изменит состояние playbook."},
	"order.archive_keeps_on":          {"The playbook's versions, runs, pages and history stay; it is only hidden from the list and takes no new run. There is no deletion.", "Версии playbook, его run, страницы и история остаются; он лишь скрыт из списка и не берёт новый run. Удаления нет."},
	"order.archive_rb_on":             {"The same card with off brings it back.", "Та же карточка с off вернёт его."},
	"order.archive_keeps_off":         {"Nothing is lost: the playbook shows in the list again and takes new runs.", "Ничего не потеряно: playbook снова виден в списке и берёт новый run."},
	"order.archive_rb_off":            {"Archive it again with a new card.", "Архивируйте его снова новой карточкой."},
	"order.declined":                  {"Declined: nothing was changed. Ask for a new card if it is still wanted.", "Отклонено: ничего не изменено. Попросите новую карточку, если она ещё нужна."},
	"order.nothing_changed":           {"Nothing was changed: %s", "Ничего не изменено: %s"},
	"order.why_default":               {"the plugin did not take it", "плагин не принял это"},
	"order.done_cancel":               {"Run %s was cancelled by @%s.", "Run %s отменён @%s."},
	"order.done_archive":              {"Playbook %s was archived by @%s. Its history stays.", "Playbook %s архивирован @%s. Его история остаётся."},
	"order.done_restore":              {"Playbook %s was brought back from the archive by @%s.", "Playbook %s возвращён из архива @%s."},
	"run.cancelled":                   {"Run %s was cancelled by @%s: %s", "Run %s отменён @%s: %s"},
	"run.cancelled_actors":            {"\n%s: the run is over, stop what you are doing for it.", "\n%s: run окончен, остановите то, что для него делаете."},
	"run.withdrawn":                   {"Run %s was cancelled by @%s before its go: %s", "Run %s отменён @%s до «добро»: %s"},

	// --- the first post of a run and a ping (request.go, waits.go) ---
	"run.requested_post": {"▶ Run %s of %s, version %d — asked for by @%s (%s). Values: %s.", "▶ Run %s из %s, версия %d — просит @%s (%s). Значения: %s."},
	"ping.msg":           {"%s@%s asks for step %s «%s» of run %s.", "%s@%s просит шаг %s «%s» run %s."},
}

// normalizeLang is the language the plugin speaks (D67): "en" when the setting says so (any case, spaces around); "ru"
// otherwise (empty, "ru" or anything unknown), the default.
func normalizeLang(s string) string {
	if strings.ToLower(strings.TrimSpace(s)) == "en" {
		return "en"
	}
	return defaultLang
}

// trIn is one phrase in `lang`, `%`-filled with args; an unknown language gives the default Russian, a missing Russian
// translation gives English, and an unknown id gives the id itself. A phrase with no args is returned as it is (no `%`
// processing).
func trIn(lang, id string, args ...any) string {
	row, ok := chatText[id]
	if !ok {
		return id
	}
	text := row.en
	if normalizeLang(lang) == "ru" && row.ru != "" {
		text = row.ru
	}
	if len(args) == 0 {
		return text
	}
	return fmt.Sprintf(text, args...)
}

// lang is the language of the plugin's settings.
func (p *Plugin) lang() string {
	return normalizeLang(p.settings().Lang)
}

// tr is one phrase in the plugin's configured language (D66, D67).
func (p *Plugin) tr(id string, args ...any) string {
	return trIn(p.lang(), id, args...)
}

// confirmTitle says whether the title line after the head of a card is "🛡 **Confirm: <do>**" for any of the actions given
// (one per language, D66: a press is accepted in either language whatever the setting says now).
func confirmTitled(rest string, dos ...string) bool {
	title, _, _ := strings.Cut(rest, "\n")
	for _, do := range dos { // a card carries the words of `do` (cardSpec); one posted before D87 carries it as it was
		if title == "🛡 **Confirm: "+do+"**" || title == "🛡 **Confirm: "+cardWords(do, maxConfirmDo)+"**" {
			return true
		}
	}
	return false
}

// legacyChatText holds the earlier Russian wording of the phrases a press is read against, so a card posted before a rewording is still
// accepted (D66, D71): id -> the texts it had before.
var legacyChatText = map[string][]string{
	"standing.withdraw_explain_keep": {"остаётся как выдано; запуски в его границах могут начинаться сами"},
	"standing.withdraw_explain_now":  {"запуски под ним встанут на следующей отметке, и новый запуск не начнётся, пока человек не выдаст согласие снова"},
	"grant.withdraw_explain_now":     {"роль теряет право сразу; запуски под ним встанут на следующей отметке"},
}

// chatTextIs says whether a text read from a card is the phrase of the id in the language, or its earlier Russian wording.
func chatTextIs(lang, id, got string) bool {
	if got == trIn(lang, id) {
		return true
	}
	if normalizeLang(lang) != "ru" {
		return false
	}
	for _, old := range legacyChatText[id] {
		if got == old {
			return true
		}
	}
	return false
}
