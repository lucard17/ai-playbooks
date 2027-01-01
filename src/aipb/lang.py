"""The fixed phrases aipb puts into chat for people, in the language of `playbook.lang` ("en" by default, "ru").

One table: a short message id -> {"en": text, "ru": text}, the text a `%` format. `say(cfg, id, *args)` picks the language
from the config and never fails on language: an unknown `lang` or a missing translation gives the English text. What stays
as it is in every language: commands (`aipb playbook start ...`), identifiers, paths, logins, and the words a playbook's author
wrote (they are content, not phrases of the tool). Log lines for developers and errors printed for the CLI user are not here.
"""

from __future__ import annotations

from typing import Optional

DEFAULT = "en"

T = {
    # --- reminders (plan_cards) ---
    "remind.approvers": {"en": "its approvers", "ru": "согласующих"},
    "remind.agree": {
        "en": "reminder: playbook %s waits for the agreement of %s — press the card above (asked %dh ago).",
        "ru": "напоминание: playbook %s ждёт согласия: %s — нажмите кнопку на карточке выше (спросили %d ч назад)."},
    "remind.step": {
        "en": "reminder: playbook %s, step %s «%s» waits for %s — press Done or Cannot on the card above (asked %dh ago).",
        "ru": "напоминание: playbook %s, шаг %s «%s» ждёт: %s — нажмите «Готово» или «Не могу» на карточке выше (спросили %d ч назад)."},
    # --- what changed in a playbook (plan_cards) ---
    "changes.file": {"en": "%s: %d changed lines (+%d -%d)", "ru": "%s: изменено строк — %d (+%d -%d)"},
    "summary.one": {"en": "playbook changed: %d file (%s)%s", "ru": "playbook изменён, файлов: %d (%s)%s"},
    "summary.many": {"en": "playbook changed: %d files (%s)%s", "ru": "playbook изменён, файлов: %d (%s)%s"},
    "diff.secret": {"en": "%s changed", "ru": "%s изменено"},
    "values.changed": {"en": "values changed: %s", "ru": "значения изменены: %s"},
    "values.secret": {"en": "%s (the value is not shown)", "ru": "%s (значение не показано)"},
    "diff.more": {"en": "… and %d more lines", "ru": "… и ещё строк: %d"},
    "fit.more": {"en": "… and %d more steps", "ru": "… и ещё шагов: %d"},
    "fit.commands": {"en": "(its commands are in the post above, as written)", "ru": "(команды — в сообщении выше, как написано)"},
    "card.commands": {"en": "playbook %s — what the card below says in commands, as written:\n%s",
                      "ru": "playbook %s — что карточка ниже говорит командами, как написано:\n%s"},
    # --- the playbook as a markdown post (plan_md) ---
    "md.playbook": {"en": "Playbook", "ru": "Playbook"},
    "md.goal": {"en": "Goal", "ru": "Цель"},
    "md.values": {"en": "Values of this run:", "ru": "Значения этого run:"},
    "md.empty": {"en": "(empty)", "ru": "(пусто)"},
    "md.unset": {"en": "(not set)", "ru": "(не задано)"},
    "md.step": {"en": "Step", "ru": "Шаг"},
    "who.no_bot": {"en": "(no bot)", "ru": "(нет бота)"},
    "md.what": {"en": "What", "ru": "Что"},
    "md.who": {"en": "Who", "ru": "Кто"},
    "md.condition": {"en": "Condition", "ru": "Условие"},
    "md.loop": {"en": "Loop", "ru": "Цикл"},
    "md.body": {"en": "Body", "ru": "Тело"},
    "md.loop_while": {"en": "while — the condition is checked before each pass", "ru": "while — условие проверяется перед каждым витком"},
    "md.loop_do": {"en": "do ... while — the body runs once before the first check", "ru": "do ... while — тело проходит один раз до первой проверки"},
    "md.require": {"en": "Needs first", "ru": "Сначала нужно"},
    "md.do": {"en": "Do", "ru": "Сделать"},
    "md.after": {"en": "After", "ru": "После"},
    "md.within": {"en": "Within", "ru": "За время"},
    "md.title": {"en": "Title", "ru": "Название"},
    "md.approvers": {"en": "Approvers", "ru": "Согласующие"},
    "md.modes": {"en": "How the actors are told", "ru": "Как оповещаются исполнители"},
    "md.go": {"en": "Waits for the go of a person at its start", "ru": "В начале ждёт «добро» человека"},
    "md.plan_go": {"en": "Go", "ru": "Добро"},
    "md.plan_lock": {"en": "Lock", "ru": "Блокировка"},
    "md.plan_night": {"en": "Night", "ru": "Ночь"},
    "md.recovery": {"en": "A recovery: it runs only when a step fails into it", "ru": "Восстановление: запускается, только когда в него упал шаг"},
    "md.branch": {"en": "Branch", "ru": "Ветка"},
    "md.then": {"en": "runs only if %s is yes", "ru": "выполняется, только если %s — да"},
    "md.otherwise": {"en": "runs only if %s is no", "ru": "выполняется, только если %s — нет"},
    "md.noreturn": {"en": "No return: nothing after it may be rolled back", "ru": "Точка невозврата: после неё ничего не откатывается"},
    "md.not_before": {"en": "Not before", "ru": "Не раньше"},
    "md.not_after": {"en": "Not after", "ru": "Не позже"},
    "md.if_yes": {"en": "If yes", "ru": "Если да"},
    "md.if_no": {"en": "If no", "ru": "Если нет"},
    "md.nothing": {"en": "nothing", "ru": "ничего"},
    "md.done": {"en": "Done when", "ru": "Готово, когда"},
    "md.else": {"en": "If not", "ru": "Иначе"},
    "md.link": {"en": "%s at commit %s:", "ru": "%s в коммите %s:"},
    "md.agreed": {"en": "Agreed (object, operations, criteria)", "ru": "Согласовано (объект, операции, критерии)"},
    "md.explanations": {"en": "Explanations (may change without a new agreement)", "ru": "Пояснения (могут меняться без нового согласия)"},
    "md.note": {"en": "Note", "ru": "Заметка"},
    "md.variants": {"en": "Variants", "ru": "Варианты"},
    "ask.card_steps": {"en": "The steps, who does each, and the values are in the post above — read it before you press.",
                       "ru": "Шаги, кто что делает, и значения — в сообщении выше: прочитайте его, прежде чем нажимать."},
    "ask.mode_flexible": {
        "en": "Mode: flexible — explanations (say, note) and the choice of a step's variant may change without a new agreement; the object, the operations and the criteria are agreed as written.",
        "ru": "Режим: гибкий — пояснения (say, note) и выбор варианта шага могут измениться без нового согласия; объект, операции и критерии согласованы как написано."},
    "draft.card_intro": {
        "en": "Mode: draft — the frame is agreed; step revisions inside the frame need no further press.",
        "ru": "Режим: черновик — согласована рамка; правки шагов внутри рамки не требуют нового нажатия."},
    "draft.card_frame": {"en": "Author: %s; Performers: %s", "ru": "Автор: %s; исполнители: %s"},
    "draft.card_allow": {"en": "Allowed: %s", "ru": "Разрешено: %s"},
    "draft.card_once": {"en": "One-time: %s", "ru": "Однократно: %s"},
    "draft.card_once_rule": {
        "en": "check spends no permit; reserve is taken on launch; an unknown result blocks a repeat until reconciled",
        "ru": "проверка не тратит пропуск; пропуск берётся при старте; неизвестный исход блокирует повтор до разбора"},
    "draft.card_require": {"en": "Require: %s", "ru": "Требуется: %s"},
    "draft.card_must": {"en": "Must: %s", "ru": "Критерии: %s"},
    "draft.card_order": {"en": "Order: %s", "ru": "Порядок: %s"},
    "draft.card_attempts": {"en": "Attempts: %s", "ru": "Попыток: %s"},
    # --- the agreement card (ask) ---
    "ask.do": {"en": "agree to playbook %s @%s: %s", "ru": "Согласовать playbook %s @%s: %s"},
    "ask.step": {"en": "%s %s — %s", "ru": "%s %s — за %s"},
    "ask.unwoken": {"en": "%s will not be woken when closed: %s", "ru": "%s не проснётся, если закрыт: %s"},
    "wake.registry": {"en": "not in the registry", "ru": "нет в реестре"},
    "wake.relaunch": {"en": "relaunch=%s", "ru": "перезапуск=%s"},
    "wake.resume": {"en": "no session to resume", "ru": "нет сессии, которую можно продолжить"},
    "card.full": {"en": "playbook %s — the steps in full, as written (%d of %d):\n%s",
                  "ru": "playbook %s — шаги полностью, как написано (%d из %d):\n%s"},
    "ask.goal_aside": {"en": "(the goal holds commands — in the post above, as written)",
                       "ru": "(цель содержит команды — в сообщении выше, как написано)"},
    "ask.headsup": {"en": " Heads-up: ", "ru": " Внимание: "},
    "ask.approvers": {
        "en": " Approvers: %s (any one may press; a press by anyone else agrees nothing).",
        "ru": " Согласующие: %s (достаточно подтверждения любого из них; подтверждение другого человека ничего не согласует)."},
    "ask.keeps": {
        "en": "anything not in the playbook still asks; any edit of the playbook withdraws the agreement",
        "ru": "всё, чего нет в playbook, по-прежнему спрашивает; любая правка playbook отзывает согласие"},
    "ask.keeps_part": {
        "en": "anything not in the playbook still asks; this agrees only the %s, an edit of it withdraws only that agreement",
        "ru": "всё, чего нет в playbook, по-прежнему спрашивает; это согласует только %s, правка этой части отзывает только её согласие"},
    "part.concept": {"en": "agreement of the concept", "ru": "согласие концепта"},
    "part.values": {"en": "agreement of the values", "ru": "согласие значений"},
    "ask.rollback": {
        "en": "stop it at any step with: aipb playbook stop %s <step>",
        "ru": "остановить можно на любом шаге: aipb playbook stop %s <step>"},
    "ask.changed_post": {
        "en": "playbook %s — what changed in the playbook since it was agreed:\n```\n%s\n```",
        "ru": "playbook %s — что изменилось в playbook с тех пор, как его согласовали:\n```\n%s\n```"},
    "ask.pressed_no": {
        "en": "playbook %s: the agreement card was pressed ❌ %s — nothing is declined; ask again: aipb playbook ask %s",
        "ru": "playbook %s: на карточке согласования нажата ❌, %s — ничего не отклонено; спросить снова: aipb playbook ask %s"},
    "ask.pressed_by_other": {"en": "by %s, who is not an approver (%s)", "ru": "это сделал %s, он не из согласующих (%s)"},
    "ask.wrong_press_post": {
        "en": "playbook %s, step %s «%s»: the card was pressed by %s, but it is %s's — nothing is marked; a new card for %s follows",
        "ru": "playbook %s, шаг %s «%s»: карточку нажал %s, но она для %s — ничего не отмечено; для %s придёт новая карточка"},
    "ask.pressed_unknown": {
        "en": "but ai-most did not say who pressed (the approvers are %s)",
        "ru": "неизвестно, кто нажал (согласующие: %s)"},
    "ask.pressed_err": {
        "en": "playbook %s: the agreement card was pressed by %s — %s",
        "ru": "playbook %s: карточку согласования нажал %s — %s"},
    "ask.someone": {"en": "someone unknown", "ru": "кто-то неизвестный"},
    # --- the person's step card (ask_step) ---
    "step.do_cond": {"en": "the answer of condition %s%s of playbook %s (@%s)", "ru": "Ответ на условие %s%s playbook %s (@%s)"},
    "step.do": {"en": "the ok of step %s%s of playbook %s (@%s)", "ru": "Подтвердить шаг %s%s playbook %s (@%s)"},
    "step.why_cond": {"en": "condition %s%s is decided by %s (a person)", "ru": "условие %s%s решает %s (человек)"},
    "step.why": {"en": "step %s%s is %s's (a person's step)", "ru": "шаг %s%s — за %s (шаг человека)"},
    "step.cond_steps": {"en": "yes — the then-branch runs; no — the otherwise branch",
                        "ru": "«да» — выполнится ветка «тогда»; «нет» — ветка «иначе»"},
    "step.loop_steps": {"en": "yes — another pass of the loop; no — leave the loop",
                        "ru": "«да» — ещё виток цикла; «нет» — выйти из цикла"},
    "step.done_when": {"en": "done when: ", "ru": "готово, когда: "},
    "step.yes_no": {
        "en": "yes = Done: the step is marked done by you; no = Cannot: the step is marked failed and its If not (%s) runs",
        "ru": "«да» = Готово: шаг отмечается выполненным вами; «нет» = Не могу: шаг отмечается проваленным и срабатывает «если не вышло» (%s)"},
    "step.keeps": {"en": "every other step of the playbook stays as agreed", "ru": "все остальные шаги playbook остаются как согласовано"},
    "step.rollback": {"en": "stop the playbook at any step with: aipb playbook stop %s %s",
                      "ru": "остановить playbook можно на любом шаге: aipb playbook stop %s %s"},
    # --- the go card of a Confirm step (ask_go) ---
    "go.do": {"en": "step %s%s of playbook %s", "ru": "Шаг %s%s playbook %s"},
    "go.why": {"en": "the playbook is agreed (@%s); this step is marked Confirm — it needs your go now",
               "ru": "playbook согласован (@%s); этот шаг помечен «Confirm» — сейчас нужно ваше «поехали»"},
    "go.keeps": {"en": "the other steps of the playbook", "ru": "остальные шаги playbook"},
    "go.rb_fix": {"en": "fixed again by its actor, at most %d rounds", "ru": "исполнитель исправит снова, не больше %d раз"},
    "go.rb_rollback": {"en": "the actor rolls this step back", "ru": "исполнитель откатит этот шаг"},
    "go.rb_stop": {"en": "the playbook stops", "ru": "playbook останавливается"},
    "go.rb_run": {"en": "recovery %s takes over", "ru": "дальше идёт шаг восстановления %s"},
    "go.rb_default": {"en": "stop", "ru": "остановка"},
    # --- the thread's first post (plan_handover.ensure_thread) ---
    "thread.head": {"en": "playbook %s — %s%s\n**Goal:** %s\n%s", "ru": "playbook %s — %s%s\n**Цель:** %s\n%s"},
    "origin": {"en": " (agreed by autorun: standing agreement of %s, digest %s, run by %s)",
               "ru": " (согласован автозапуском: постоянное согласие %s, дайджест %s, запустил %s)"},
    # --- the shared playbook (plan_share) ---
    "share.pressed_other": {
        "en": "playbook %s: the agreement card was pressed by %s, who is not an approver (%s) — nothing is agreed; ask again: "
              "aipb playbook ask %s",
        "ru": "playbook %s: карточку согласования нажал %s, он не из согласующих (%s) — ничего не согласовано; спросить снова: "
              "aipb playbook ask %s"},
    # --- handover notices (plan_handover.notify and friends) ---
    "n.cond_person": {
        "en": "playbook %s, condition %s is yours: %s — answer on its card in this thread (aipb playbook ask %s %s); if the chat "
              "is unavailable, type /playbook agree %s %s yes or /playbook agree %s %s no",
        "ru": "playbook %s, условие %s — ваше: %s — ответьте на его карточке в этом треде (aipb playbook ask %s %s); если чат "
              "недоступен, напишите /playbook agree %s %s yes или /playbook agree %s %s no"},
    "n.cond_actor": {
        "en": "playbook %s, condition %s is yours: %s. Check it and answer once — aipb playbook decide %s %s yes|no "
              "--proof \"<what the answer rests on>\".",
        "ru": "playbook %s, условие %s — ваше: %s. Проверьте и ответьте один раз — aipb playbook decide %s %s yes|no "
              "--proof \"<what the answer rests on>\"."},
    "n.loop_person": {
        "en": "playbook %s, loop condition %s is yours: %s — answer on its card in this thread (aipb playbook ask %s %s); "
              "yes — another pass, no — leave the loop; if the chat is unavailable, type /playbook agree %s %s yes or "
              "/playbook agree %s %s no",
        "ru": "playbook %s, условие цикла %s — ваше: %s — ответьте на его карточке в этом треде (aipb playbook ask %s %s); "
              "«да» — ещё виток, «нет» — выйти из цикла; если чат недоступен, напишите /playbook agree %s %s yes или "
              "/playbook agree %s %s no"},
    "n.loop_actor": {
        "en": "playbook %s, loop condition %s is yours: %s. Check it and answer once — aipb playbook decide %s %s yes|no "
              "--proof \"<what the answer rests on>\" (yes — another pass, no — leave the loop).",
        "ru": "playbook %s, условие цикла %s — ваше: %s. Проверьте и ответьте один раз — aipb playbook decide %s %s yes|no "
              "--proof \"<what the answer rests on>\" («да» — ещё виток, «нет» — выйти из цикла)."},
    "n.iteration": {
        "en": " (iteration %d)",
        "ru": " (итерация %d)"},
    "n.step_person": {
        "en": "playbook %s, step %s «%s» is yours: %s. When it is so — press Done on its card in this thread; if the chat is "
              "unavailable, type /playbook agree %s %s",
        "ru": "playbook %s, шаг %s «%s» — ваш: %s. Когда это так — нажмите «Готово» на его карточке в этом треде; если чат "
              "недоступен, напишите /playbook agree %s %s"},
    "n.step_actor": {
        "en": "playbook %s, step %s «%s» is yours — aipb playbook start %s %s. Done when: %s. The playbook is agreed: do it "
              "without asking; anything not in it — aipb playbook stop and ask.",
        "ru": "playbook %s, шаг %s «%s» — ваш — aipb playbook start %s %s. Готово, когда: %s. Playbook согласован: делайте "
              "без вопросов; всё, чего в нём нет, — aipb playbook stop и спросите."},
    "n.step_variant": {
        "en": "playbook %s, step %s «%s» is yours — aipb playbook start %s %s --variant <name> --why \"<reason>\" "
              "(the step has variants: %s). The playbook is agreed: do it without asking; anything not in it — "
              "aipb playbook stop and ask.",
        "ru": "playbook %s, шаг %s «%s» — ваш — aipb playbook start %s %s --variant <name> --why \"<reason>\" "
              "(у шага есть варианты: %s). Playbook согласован: делайте без вопросов; всё, чего в нём нет, — "
              "aipb playbook stop и спросите."},
    "n.confirm_suffix": {
        "en": " This step is marked Confirm: `aipb playbook start` asks the person for the go first.",
        "ru": " Шаг помечен «Confirm»: `aipb playbook start` сначала спросит у человека «поехали»."},
    "n.go": {
        "en": "playbook %s, step %s «%s»: the person gave the go — aipb playbook start %s %s now, and do it without asking.",
        "ru": "playbook %s, шаг %s «%s»: человек сказал «поехали» — запускайте aipb playbook start %s %s и делайте без вопросов."},
    "n.recovered": {
        "en": "playbook %s: recovery %s done (%s) — the playbook is rolled back and stopped. What next? Edit the playbook and "
              "agree it again (aipb playbook ask %s; the terminal, if the chat is unavailable: /playbook agree %s), or leave it stopped.",
        "ru": "playbook %s: восстановление %s выполнено (%s) — playbook откачен и остановлен. Что дальше? Поправьте playbook и "
              "согласуйте снова (aipb playbook ask %s; в терминале, если чат недоступен: /playbook agree %s), или оставьте остановленным."},
    "n.stop_recovery": {
        "en": "playbook %s: step %s «%s» (%s) %s — recovery %s runs now; you are told when it is done.",
        "ru": "playbook %s: шаг %s «%s» (%s) %s — сейчас идёт восстановление %s; когда закончится, вам скажут."},
    "n.stop": {
        "en": "playbook %s stopped at step %s «%s» (%s): %s. What next? Edit the playbook and agree it again (aipb playbook ask %s; "
              "the terminal, if the chat is unavailable: /playbook agree %s), or leave it stopped.",
        "ru": "playbook %s остановлен на шаге %s «%s» (%s): %s. Что дальше? Поправьте playbook и снова согласуйте (aipb playbook ask %s; "
              "в терминале, если чат недоступен: /playbook agree %s), или оставьте остановленным."},
    "n.done": {"en": "playbook %s is done: %s", "ru": "playbook %s выполнен: %s"},
    "n.taken": {
        "en": "playbook %s: step %s «%s» was taken over by %s (%s). Stop at once — it is not yours any more.",
        "ru": "playbook %s: шаг %s «%s» перехватил %s (%s). Остановитесь сразу — он больше не ваш."},
    "n.overdue": {
        "en": "playbook %s: step %s «%s» (%s) runs longer than %s. Ask the actor what is going on; no answer — "
              "bring it to the person.",
        "ru": "playbook %s: шаг %s «%s» (%s) идёт дольше, чем %s. Спросите исполнителя, что происходит; нет ответа — "
              "скажите человеку."},
    "n.default_within": {"en": "the default", "ru": "положено по умолчанию"},
    "n.autorun": {
        "en": "playbook %s started by autorun (%s; %s) — standing agreement of %s %s; stop it: aipb playbook stop %s "
              "<step> --why \"…\"",
        "ru": "playbook %s запущен автозапуском (%s; %s) — постоянное согласие %s %s; остановить: aipb playbook stop %s "
              "<step> --why \"…\""},
    "n.draft": {
        "en": "autorun draft of concept %s: %s, created by %s, waits for you — aipb playbook ls shows why. Further drafts of "
              "this concept are not announced for %ds.",
        "ru": "черновик автозапуска по концепту %s: %s, создал %s, ждёт вас — почему, покажет aipb playbook ls. О новых "
              "черновиках этого концепта не сообщаем %d с."},
    "n.draft_each": {
        "en": "autorun draft of concept %s: %s, created by %s, waits for you — aipb playbook ls shows why. Every draft of "
              "this concept is announced.",
        "ru": "черновик автозапуска по концепту %s: %s, создал %s, ждёт вас — почему, покажет aipb playbook ls. О каждом "
              "черновике этого концепта сообщаем."},
    "n.changed": {
        "en": "playbook %s — changed: %s (agreed %s). Agree again: aipb playbook ask %s (a card with buttons) or "
              "/playbook agree %s; steps done and untouched keep their marks.",
        "ru": "playbook %s — изменён: %s (согласован %s). Согласуйте снова: aipb playbook ask %s (карточка с кнопками) или "
              "/playbook agree %s; выполненные и нетронутые шаги сохраняют отметки."},
    "n.files_differ": {"en": "the files differ from the agreed ones", "ru": "файлы отличаются от согласованных"},
}


def lang_of(cfg: Optional[dict]) -> str:
    v = ((cfg or {}).get("playbook") or {}).get("lang")
    return v if isinstance(v, str) and v else DEFAULT


# Notices to an agent session, not to a person: the skill describes them in English and an agent acts on their commands, so
# they stay English whatever `playbook.lang` says.
FOR_AGENTS = ("n.cond_actor", "n.loop_actor", "n.step_actor", "n.step_variant", "n.confirm_suffix", "n.go", "n.taken", "n.overdue")
for _id in FOR_AGENTS:
    T[_id]["ru"] = T[_id]["en"]


def say(cfg: Optional[dict], mid: str, *args) -> str:
    """The phrase `mid` in the configured language, `%`-filled with `args`; English where the language or the phrase
    lacks a translation. A phrase with no arguments is returned as it is (no `%` processing)."""
    row = T[mid]
    text = row.get(lang_of(cfg)) or row[DEFAULT]
    return text % args if args else text
