# TODO — Rencana Perbaikan & Peningkatan RENSTRA

Daftar perbaikan, audit keamanan, dan pengembangan fitur antar versi.

---

## Rilis v1.5.0 (Decoupled UI Hot-Sync, Background Jobs, `@every`/`@once` Cron & Live Runtime Control)

- [x] **Decoupled Web UI Sync Tanpa Rilis Binary (`uisync.go`, `ui_cmd.go`, `dashboard.go`, `telegram_sys.go`)**
  - **Lokasi:** [`internal/dashboard/uisync.go`](internal/dashboard/uisync.go), [`internal/dashboard/api_system.go`](internal/dashboard/api_system.go), [`cmd/renstra/ui_cmd.go`](cmd/renstra/ui_cmd.go), [`cmd/renstra/dashboard.go`](cmd/renstra/dashboard.go), [`cmd/renstra/telegram_sys.go`](cmd/renstra/telegram_sys.go), [`internal/config/config.go`](internal/config/config.go)
  - **Fitur:** Seleksi manifest semver lintas branch (`main` & `feat/core-agent`), endpoint `GET /api/ui/status?remote=1`, background auto-sync periodik (`dashboard.auto_sync_ui`), perintah `renstra ui [status|sync|reset]` & `/dashboard sync|reset`, indikator banner update di topbar Dashboard, serta reload live `ReloadUIFS()`.
- [x] **Background Job Runner (`job` tool & `/jobs`), Cron `@every`/`@once`/`@in` & Konsistensi Timestamp UTC**
  - **Lokasi:** [`internal/tool/job.go`](internal/tool/job.go), [`internal/tool/terminal.go`](internal/tool/terminal.go), [`internal/cron/cron.go`](internal/cron/cron.go), [`internal/tool/cron.go`](internal/tool/cron.go), [`internal/store/dashboard.go`](internal/store/dashboard.go), [`cmd/renstra/telegram_cron.go`](cmd/renstra/telegram_cron.go)
  - **Fitur:** Tool `job` (`start|status|tail|list|stop`) dengan isolasi env aman & notifikasi Telegram saat selesai; dukungan schedule `@every <dur>`, `@once <timestamp>`, `@in <dur>`, `@at <timestamp>` dengan auto-disable pasca eksekusi sekali jalan; serta normalisasi timestamp UTC RFC3339 pada tabel Turns & Sessions.
- [x] **Web Dashboard `v1.5.0`: Runtime Settings, Doctor Auto-Fix, Turn Trace Filter & SSE Chat Streaming**
  - **Lokasi:** [`internal/config/settings.go`](internal/config/settings.go), [`cmd/renstra/doctor.go`](cmd/renstra/doctor.go), [`internal/dashboard/api_system.go`](internal/dashboard/api_system.go), [`internal/dashboard/ui/`](internal/dashboard/ui/index.html)
  - **Fitur:** `GET/POST /api/config`, `GET /api/doctor`, `POST /api/doctor/fix` (+ `renstra doctor --fix` & `/doctor fix`), `POST /api/chat/stream` SSE streaming + Session Picker & Model Dropdown, modal Runtime Settings di Overview, filter klik `#turn_id` di Live Logs, pencarian Session + `Next Run`/`Last Run` + panel Background Jobs di Sessions & Cron, serta perpindahan Dark/Light theme bebas flash (`theme-switching`).

---

## Rilis v1.4.5 (Anti-Timeout In-Turn Context Pruning, Loop & Repetition Guard, Rule Anchoring & `/doctor`)

- [x] **Perbaikan Akar Penyebab Timeout & Ledakan Token Turn Panjang (`context_prune.go`, `terminal.go`, `anthropic`/`google`)**
  - **Lokasi:** [`internal/agent/context_prune.go`](internal/agent/context_prune.go), [`internal/agent/runner.go`](internal/agent/runner.go), [`internal/tool/terminal.go`](internal/tool/terminal.go), [`internal/provider/anthropic/client.go`](internal/provider/anthropic/client.go), [`internal/provider/google/client.go`](internal/provider/google/client.go), [`cmd/renstra/setup.go`](cmd/renstra/setup.go), [`cmd/renstra/telegram_config.go`](cmd/renstra/telegram_config.go)
  - **Perbaikan:** Mencegah loop `summarize()` tak berguna saat `CanCompact` tidak punya titik potong `RoleUser`, menambahkan *in-turn observation masking* + *safe block folding* (`PrepareRequestHistory`) agar token input tetap ramping di turn 20–80 langkah tanpa memutus pasangan `tool_calls`/`tool`, memblokir polling `sleep > 30s` di `terminal` dengan panduan background/`cron`, memindahkan HTTP timeout Anthropic & Google ke `ResponseHeaderTimeout`, serta memperbarui default setup & tombol `/config` (`80`/`120` iter, `30m`/`60m`).
- [x] **Anti-Pesan Berulang & Streaming Telegram Bersih (`loop_guard.go`, `stream.go`, `fallback.go`, `tool.go`, `execute.go`)**
  - **Lokasi:** [`internal/agent/loop_guard.go`](internal/agent/loop_guard.go), [`internal/telegram/stream.go`](internal/telegram/stream.go), [`internal/telegram/stream_helpers.go`](internal/telegram/stream_helpers.go), [`internal/agent/fallback.go`](internal/agent/fallback.go), [`internal/tool/tool.go`](internal/tool/tool.go), [`internal/tool/send_telegram.go`](internal/tool/send_telegram.go), [`internal/agent/execute.go`](internal/agent/execute.go)
  - **Perbaikan:** Deteksi loop 4 lapis (pengulangan eksak 3x, siklus bolak-balik `A↔B`, output tool stagnan identik, dan narasi asisten berulang + hard-stop otomatis), reset buffer stream (`ResetStepText`) saat retry/fallback & pergantian iterasi agar teks tidak menumpuk/ganda, proteksi blok status `🧭 Langkah` & `⏳ Menjalankan` agar tidak terpotong batas 4096 char, supresi balasan akhir duplikat bila sudah terkirim identik via `send_telegram` (`IsDuplicateDelivery`), serta menaikkan kualitas log `tool_approval` (auto-allow config ke `DEBUG` + ringkasan argumen).
- [x] **Rule Anchoring, Auto-Sync Memori Disk & Penguatan Prompt (`rule_guard.go`, `memory.go`, `prompt.go`, `compress.go`)**
  - **Lokasi:** [`internal/agent/rule_guard.go`](internal/agent/rule_guard.go), [`internal/memory/memory.go`](internal/memory/memory.go), [`internal/agent/prompt.go`](internal/agent/prompt.go), [`internal/agent/compress.go`](internal/agent/compress.go)
  - **Perbaikan:** Injeksi otomatis `[PENGINGAT ATURAN AKTIF]` (persona, larangan `"jangan ..."`, aturan `USER.md`/`MEMORY.md`/`SOUL.md`) setelah kompaksi, setiap 6 iterasi turn panjang, dan setelah hasil tool `[untrusted]`; deteksi perubahan disk otomatis via `ModStamp()` saat `SOUL.md`/`MEMORY.md`/`USER.md` diedit di luar tool; peningkatan auto-recall Smart Memory (5 fakta); serta preservasi aturan/larangan user saat kompaksi.
- [x] **Diagnosa Kesehatan Mandiri `/doctor` & `renstra doctor` + Telemetri Detail Log (`telemetry.go`, Dashboard Live Logs & Playground)**
  - **Lokasi:** [`cmd/renstra/doctor.go`](cmd/renstra/doctor.go), [`internal/agent/telemetry.go`](internal/agent/telemetry.go), [`internal/agent/execute.go`](internal/agent/execute.go), [`internal/dashboard/api_manage.go`](internal/dashboard/api_manage.go), [`internal/dashboard/api_chat.go`](internal/dashboard/api_chat.go), [`internal/dashboard/ui/`](internal/dashboard/ui/index.html)
  - **Fitur:** Audit cepat 1 klik untuk timeout/iterasi lama di `config.yaml`, kesiapan API key & fallback, kuota memori, SQLite, keamanan Dashboard, dan log error/warn; event log terstruktur lengkap (`turn_started`, `llm_step`, `tool_executed` dengan argumen/durasi/output preview, `turn_finished` ber-cost & context%), filter level `DEBUG`, preset `Tools`/`LLM Steps`/`Guards`, ringkasan key-value pada modal Log Details, sinkronisasi penuh model & alias di Web Dashboard (`/api/accounts`), dropdown pilihan model di Chat Playground (`/chat`), serta tata letak baru **Sessions & Cron** (Sessions di atas + panel Cron collapsible).

---

## Rilis v1.4.0 (Long-Horizon Reliability, Smart Episodic Memory, Enhanced Dashboard Analytics & Clean Service Restart Notification)

- [x] **Long-Horizon Engine & Fix Timeout/Status Error Setelah Pengiriman Laporan**
  - **Lokasi:** [`internal/agent/runner.go`](internal/agent/runner.go), [`internal/config/config.go`](internal/config/config.go), [`internal/tool/tool.go`](internal/tool/tool.go), [`internal/tool/send_telegram.go`](internal/tool/send_telegram.go)
  - **Perbaikan:** Menaikkan batas bawaan ke `80` iterasi dan `30m` turn timeout, menyuntikkan soft wrap-up nudge menjelang batas iterasi/waktu, melacak pengiriman via `send_telegram` (`WasChatDelivered`) agar timeout pasca-laporan tidak mengirim error & `.log` palsu, serta menyimpan checkpoint langkah.
- [x] **Progress Thinking & Tool Eksekusi Jelas di Telegram**
  - **Lokasi:** [`internal/telegram/stream.go`](internal/telegram/stream.go), [`internal/telegram/stream_helpers.go`](internal/telegram/stream_helpers.go), [`cmd/renstra/telegram_handler.go`](cmd/renstra/telegram_handler.go)
  - **Perbaikan:** Menambahkan indikator langkah `🧭 Langkah X/Y · elapsed`, breadcrumb tool selesai (`✓ tool`), pemisahan paragraf thinking antar iterasi, pembersihan pesan draft `⏳` saat selesai (`Finalize` / `CleanupOnError`), dan pesan `✅ Selesai (laporan terkirim)` bila output dikirim langsung via `send_telegram`.
- [x] **Smart AI Agent Memory (SQLite Episodic Facts + Auto-Recall Otomatis)**
  - **Lokasi:** [`internal/store/memory_facts.go`](internal/store/memory_facts.go), [`internal/tool/agent_tools.go`](internal/tool/agent_tools.go), [`internal/agent/runner.go`](internal/agent/runner.go)
  - **Fitur:** Menambah tabel `memory_facts` dengan ranking BM25/trigram, memperluas tool `memory` dengan action `append|delete|remember|recall` (scoped `global` / `chat`), serta auto-recall memori relevan secara otomatis ke context prompt pada setiap turn baru.
- [x] **Upgrade Web Dashboard: Detailed Logs, Per-Model Token Analytics, Fallback Chain & Smart Memory**
  - **Lokasi:** [`internal/store/usage_models.go`](internal/store/usage_models.go), [`internal/dashboard/server.go`](internal/dashboard/server.go), [`internal/dashboard/api_chat.go`](internal/dashboard/api_chat.go), [`internal/config/account.go`](internal/config/account.go), [`internal/dashboard/ui/`](internal/dashboard/ui/index.html)
  - **Fitur:** Modal detail Log JSON lengkap + Copy + quick event presets, tabel **Token Consumption by Model (30 Days)** (`Requests`, `Tokens In`, `Tokens Out`, `Est. Cost`), editor **Fallback Chain & Smart Routing** (`POST /api/fallback/save`), inspector **Smart Episodic Memory Facts**, serta tombol **Restart Service** di topbar.
- [x] **Perbaikan `renstra service` / `renstra restart` + Notifikasi Konfigurasi ke Telegram & `/service`**
  - **Lokasi:** [`cmd/renstra/service_notify.go`](cmd/renstra/service_notify.go), [`cmd/renstra/restart.go`](cmd/renstra/restart.go), [`cmd/renstra/serve.go`](cmd/renstra/serve.go), [`cmd/renstra/telegram_callbacks.go`](cmd/renstra/telegram_callbacks.go), [`internal/telegram/commands.go`](internal/telegram/commands.go)
  - **Fitur:** Restart service (systemd, standalone PID, Dashboard, & `/service restart`) membersihkan proses lama, memuat konfigurasi baru, dan otomatis mengirim notifikasi lengkap ke Telegram setelah proses baru aktif (termasuk versi, PID, model, context window, fallback, MCP, skills, & URL dashboard).

---

## Rilis v1.3.5 (Hybrid Semantic Search, Web Chat Playground, Backup & Restore `.tar.gz`, MCP Studio, Multi-Model per Provider & `react_message`)

- [x] **Hybrid BM25 + Trigram/Morphological Semantic Search & Cross-Chat `session_search`**
  - **Lokasi:** [`internal/store/search.go`](internal/store/search.go), [`internal/store/messages.go`](internal/store/messages.go), [`internal/tool/session_search.go`](internal/tool/session_search.go)
  - **Fitur:** Mengganti `LIKE` kaku dengan ranking BM25 + Character Trigram Jaccard + pencocokan prefix/morfologi serta parameter `all_chats: true` lintas seluruh sesi/topik.
- [x] **Web Chat Playground (`/chat`), MCP Studio (`mcp.yaml`) & Batch Multi-Model per Provider**
  - **Lokasi:** [`internal/dashboard/api_chat.go`](internal/dashboard/api_chat.go), [`internal/dashboard/api_ops.go`](internal/dashboard/api_ops.go), [`internal/dashboard/api_manage.go`](internal/dashboard/api_manage.go), [`internal/dashboard/ui/`](internal/dashboard/ui/index.html)
  - **Fitur:** Tab **Chat Playground** (`/chat` & `POST /api/chat`) untuk uji agent/slash command dari browser, CRUD `mcp.yaml` di tab Skills Studio, serta registrasi banyak Model ID sekaligus (dipisah koma) dan pengelompokan model per provider.
- [x] **Safe Backup & Restore `.tar.gz` (`renstra backup` / `renstra restore` + Dashboard) & Historical Topic Harvester + `react_message`**
  - **Lokasi:** [`internal/store/backup.go`](internal/store/backup.go), [`cmd/renstra/dashboard.go`](cmd/renstra/dashboard.go), [`internal/telegram/bot105.go`](internal/telegram/bot105.go), [`internal/tool/telegram_manage.go`](internal/tool/telegram_manage.go)
  - **Fitur:** Snapshot `.tar.gz` konsisten (`VACUUM INTO` SQLite + `config.yaml` + `mcp.yaml` + `memory/` + `skills/`), pemulihan aman `renstra restore`, auto-harvest topik lama dari histori SQLite, serta action `react_message` (`setMessageReaction`).

---

## Rilis v1.3.2 (`telegram_manage` Native, Persistensi Topik SQLite, Injeksi `msg_id`/`reply_msg_id` & Dashboard Polish)

- [x] **Tool Native `telegram_manage` (Manajemen Topik Forum & Pesan Lengkap)**
  - **Lokasi:** [`internal/tool/telegram_manage.go`](internal/tool/telegram_manage.go), [`internal/telegram/bot105.go`](internal/telegram/bot105.go), [`internal/telegram/bot.go`](internal/telegram/bot.go), [`internal/config/config.go`](internal/config/config.go), [`cmd/renstra/serve.go`](cmd/renstra/serve.go)
  - **Fitur:** `list_topics`, `create_topic`, `rename_topic`, `close_topic`, `reopen_topic`, `delete_topic`, `delete_message`, `edit_message` (Markdown -> HTML), `pin_message`, dan `unpin_message`.
- [x] **Persistensi Daftar Topik di SQLite + `message_id` di `send_telegram` + Konteks `msg_id`/`reply_msg_id`**
  - **Lokasi:** [`internal/store/helpers.go`](internal/store/helpers.go), [`internal/telegram/reply.go`](internal/telegram/reply.go), [`internal/tool/send_telegram.go`](internal/tool/send_telegram.go)
  - **Fitur:** Daftar topik per grup (`tg_topics:<chatID>`) disimpan ke SQLite (`kv`) dan dimuat ulang saat startup; `send_telegram` mengembalikan `message_id`; konteks pesan masuk menyertakan `msg_id` dan `reply_msg_id`.
- [x] **Dashboard UI Sync Fallback & `/favicon.ico`**
  - **Lokasi:** [`internal/dashboard/uisync.go`](internal/dashboard/uisync.go), [`internal/dashboard/api_ops.go`](internal/dashboard/api_ops.go), [`internal/dashboard/ui/`](internal/dashboard/ui/styles/components.css)
  - **Perbaikan:** Fallback branch `main` -> `feat/core-agent` pada `SyncUI`, handler `/favicon.ico` -> `logo.svg`, serta baris log 1-line responsif dengan cache-buster ES module.

---

## Rilis v1.3.1 (Hybrid GitHub UI Hot-Sync, Light Theme Default, Logs Beautifier, Skills Pagination, Model/Context & Vision Fix)

- [x] **3-Layer Hybrid UI Loader & GitHub Hot-Sync**
  - **Lokasi:** [`internal/dashboard/uisync.go`](internal/dashboard/uisync.go), [`internal/dashboard/server.go`](internal/dashboard/server.go), [`internal/dashboard/api_ops.go`](internal/dashboard/api_ops.go), [`internal/config/config.go`](internal/config/config.go), [`internal/dashboard/ui/manifest.json`](internal/dashboard/ui/manifest.json)
  - **Fitur:** Urutan resolusi UI (`$RENSTRA_HOME/ui/override` -> `$RENSTRA_HOME/ui/cache` -> embedded fallback) dengan validasi `manifest.json` (`min_api_version`/`max_api_version`), endpoint `POST /api/ui/sync` & `POST /api/ui/reset`, tombol `Sync UI` di dashboard, serta header `Cache-Control: no-cache` untuk aset statis.
- [x] **Light Theme Default, Logs Beautifier, Skills Pagination & Desktop Drawer Fix**
  - **Lokasi:** [`internal/dashboard/ui/styles/`](internal/dashboard/ui/styles/tokens.css), [`internal/dashboard/ui/js/`](internal/dashboard/ui/js/views.js), [`internal/dashboard/ui/index.html`](internal/dashboard/ui/index.html)
  - **Perbaikan:** Tema terang bersih sebagai default (dengan toggle Dark), chip log terstruktur (`duration_ms` human-readable, `tokens_in`/`tokens_out`, sembunyikan `error=""` kosong), paginasi Skills (`12/halaman` + filter `All/Writable/Read-Only`), serta perbaikan tombol menu/drawer agar tersembunyi rapi di desktop dan auto-close saat resize/`Escape`.
- [x] **Akurasi Daftar Model, Context Window >32k & Auto-Vision Model Kustom**
  - **Lokasi:** [`internal/config/resolve.go`](internal/config/resolve.go), [`internal/config/config.go`](internal/config/config.go), [`internal/dashboard/api_manage.go`](internal/dashboard/api_manage.go), [`internal/dashboard/api_ops.go`](internal/dashboard/api_ops.go), [`cmd/renstra/dashboard.go`](cmd/renstra/dashboard.go)
  - **Perbaikan:** Menaikkan fallback default `DefaultModelConfig` dari `32k` ke `128k` + `Vision: true` (serta `1M` untuk `gemini-3`/`gemini-4` dan `200k` untuk `claude-*`), `ModelConfig.UnmarshalYAML` agar field `vision` yang tidak ditulis di YAML mewarisi `def.Vision`, deduplikasi daftar model + tabel `model_details` di tab Accounts & Models, serta sinkronisasi model global live dari dashboard.

---

## Rilis v1.3.0 (Web Dashboard Control Plane, Live SSE Logs, Skills Studio & Memory/Account Manager)

- [x] **Web Dashboard Single-Binary (`embed`) dengan Port & Token Konfigurabel**
  - **Lokasi:** [`internal/dashboard/server.go`](internal/dashboard/server.go), [`internal/dashboard/api_manage.go`](internal/dashboard/api_manage.go), [`internal/dashboard/ui/`](internal/dashboard/ui/index.html), [`internal/config/config.go`](internal/config/config.go), [`cmd/renstra/dashboard.go`](cmd/renstra/dashboard.go)
  - **Fitur:** Dashboard UI gelap modern tersemat langsung di binary Go (tanpa dependensi eksternal), port dapat diatur lewat `config.yaml` (`dashboard.addr` / `dashboard.port`), flag `--dashboard-port` / `--dashboard-addr` / `--no-dashboard`, atau env `RENSTRA_DASHBOARD_*`, lengkap dengan autentikasi Bearer token opsional (`dashboard.token`) dan perintah Telegram `/dashboard`.
- [x] **Live Log Hub (`slog.Handler` + SSE Real-Time + Persistent File Log)**
  - **Lokasi:** [`internal/dashboard/loghub.go`](internal/dashboard/loghub.go), [`cmd/renstra/serve.go`](cmd/renstra/serve.go), [`internal/store/dashboard.go`](internal/store/dashboard.go)
  - **Fitur:** Menangkap seluruh event terstruktur (`INFO`, `WARN`, `ERROR`, runtime error Telegram, tool approval, smart fallback, retry) ke ring buffer in-memory, file `$RENSTRA_HOME/logs/renstra.log`, dan live stream SSE `/api/logs/stream` dengan sensor secret otomatis serta tabel trace Turns terbaru.
- [x] **Kelola Skills, Memory/SOUL, Multi-Akun, Model & Cron dari Browser (+ SPA Routes & Full CRUD)**
  - **Lokasi:** [`internal/dashboard/api_manage.go`](internal/dashboard/api_manage.go), [`internal/dashboard/api_ops.go`](internal/dashboard/api_ops.go), [`internal/dashboard/ui/js/`](internal/dashboard/ui/js/app.js)
  - **Fitur:** SPA routes per tab (`/overview`, `/logs`, `/skills`, `/memory`, `/accounts`, `/cron`), Skills Studio (`SKILL.md` CRUD + reload), editor `SOUL.md`/`MEMORY.md`/`USER.md` (+ clear & quota limit), manajer multi-akun & model CRUD, reset circuit breaker, Cron CRUD + inspeksi transkrip & reset sesi, download log `.jsonl`, warning keamanan jika bind publik tanpa token, serta UI responsif Tablet & Mobile drawer.
- [x] **`/model <id> --global` & Antrean Pesan Coalesced Saat Thinking Ala Hermes**
  - **Lokasi:** [`cmd/renstra/telegram_group.go`](cmd/renstra/telegram_group.go), [`cmd/renstra/main.go`](cmd/renstra/main.go), [`internal/telegram/group.go`](internal/telegram/group.go), [`internal/telegram/bot.go`](internal/telegram/bot.go), [`internal/store/dashboard.go`](internal/store/dashboard.go)
  - **Fitur:** `/model <id> --global` mengubah model aktif di seluruh sesi, grup, dan topik serentak; pesan baru yang masuk saat bot sedang *thinking*/menjalankan tool tidak lagi membatalkan tugas berjalan, melainkan diantrekan dan digabung otomatis setelah tugas aktif selesai (tetap bisa dibatalkan instan dengan `/stop`).

---

## Rilis v1.2.8 (Anti-Lone-`>` Streaming, `send_telegram` Cross-Topic, Empty-Response Retry & Informative Tool/Turn Timeout)

- [x] **Anti-Lone-`>` Streaming Draft & Fallback Finalize**
  - **Lokasi:** [`internal/telegram/stream.go`](internal/telegram/stream.go), [`internal/telegram/send.go`](internal/telegram/send.go), [`internal/telegram/format.go`](internal/telegram/format.go)
  - **Perbaikan:** Menahan flush token awal yang hanya berisi simbol/prefix markdown (seperti `>` tunggal pada awal blockquote) hingga ada konten kata bermakna (`hasMeaningfulStreamText`), mencegah terkirimnya pesan kosong/`>` terpisah sebelum balasan penuh, serta fallback `SendMessage` jika `EditMessage` saat `Finalize` gagal.
- [x] **Tool Native `send_telegram` untuk Pesan Antar-Topik / Antar-Chat Terformat**
  - **Lokasi:** [`internal/tool/send_telegram.go`](internal/tool/send_telegram.go), [`internal/telegram/reply.go`](internal/telegram/reply.go), [`internal/config/config.go`](internal/config/config.go), [`cmd/renstra/serve.go`](cmd/renstra/serve.go)
  - **Fitur:** Menambahkan tool `send_telegram(chat_id, topic_id, text)` agar agent dapat mengirim pesan ke topik forum atau chat lain secara langsung dengan konversi Markdown -> Telegram HTML (`<blockquote>`, bold, code) otomatis.
- [x] **Retry Attempt Otomatis Jika Response API AI Kosong**
  - **Lokasi:** [`internal/agent/fallback.go`](internal/agent/fallback.go)
  - **Perbaikan:** Menambahkan hingga 2x retry otomatis (`emptyResponseMaxRetries`) pada provider/model yang sama dengan jeda singkat sebelum berpindah ke fallback atau mengembalikan error.
- [x] **Streaming Tool Progress Informatif & Diagnosis Timeout Akurat**
  - **Lokasi:** [`internal/telegram/stream.go`](internal/telegram/stream.go), [`internal/cli/stream.go`](internal/cli/stream.go), [`internal/agent/runner.go`](internal/agent/runner.go), [`internal/agent/execute.go`](internal/agent/execute.go), [`internal/telegram/error.go`](internal/telegram/error.go), [`internal/cli/error.go`](internal/cli/error.go), [`internal/provider/openai/client.go`](internal/provider/openai/client.go)
  - **Perbaikan:** Menampilkan ringkasan argumen & durasi berjalan pada status tool (`⏳ Menjalankan terminal: \`...\` (15s)`), memindahkan timeout HTTP OpenAI ke `ResponseHeaderTimeout` agar stream panjang tidak terputus, serta melacak fase aktif di `Runner.Run` sehingga error `context deadline exceeded` menampilkan detail perintah/tool/iterasi yang timeout dan dibedakan dari provider timeout di `FormatError`.

---

## Rilis v1.2.7 (Telegram Group & Forum Topics, Core Telegram Bot API 10.5, Connection Pooling & Isolasi Topik)

- [x] **Dukungan Penuh Group, Supergroup & Forum Topics (Tanpa Tolakan `"DM saya langsung"`)**
  - **Lokasi:** [`internal/telegram/bot.go`](internal/telegram/bot.go), [`internal/telegram/group.go`](internal/telegram/group.go), [`internal/telegram/reply.go`](internal/telegram/reply.go), [`cmd/renstra/telegram_handler.go`](cmd/renstra/telegram_handler.go)
  - **Fitur:** Mendukung chat `group` dan `supergroup` (otorisasi via ID grup di `allowed_users`/`allowed_chats` maupun ID pengirim `From.ID`), filter topik relevan (`allowed_topics`), mode pemicu grup (`group_mode: always|mention` untuk `@bot_username` / reply ke bot / slash command), pelacakan nama topik otomatis (`forum_topic_created` / `forum_topic_edited`), injeksi konteks `[Grup | Topik | Pengirim]`, serta isolasi histori SQLite & lock turn paralel per topik (`SessionChatID` & `lockScope`).
- [x] **Pembaruan Core Telegram Bot API 10.5 (`getMe` `BotFullInfo`, `setMySettings`, `WriteAccessAllowed.Inviter`, Expandable Quote `blocks`)**
  - **Lokasi:** [`internal/telegram/bot105.go`](internal/telegram/bot105.go), [`internal/telegram/types.go`](internal/telegram/types.go), [`internal/telegram/rich.go`](internal/telegram/rich.go), [`internal/config/config.go`](internal/config/config.go), [`cmd/renstra/serve.go`](cmd/renstra/serve.go)
  - **Fitur:** Struktur `BotFullInfo` (`active_usernames`, `inline_query_placeholder`, `needs_inline_query_location`, `has_topic_sidebar`), method `SetMySettings` (`can_join_groups`, `can_read_all_group_messages`, `has_topics_enabled`, `has_topic_sidebar`, `callback_query_mode`), pelacakan `WriteAccessAllowed.Inviter`, dan blok `RichBlockExpandableQuote` berbasis `blocks`.
- [x] **Optimasi Performa & Penanganan Turn Grup/Topik**
  - **Lokasi:** [`internal/telegram/bot.go`](internal/telegram/bot.go), [`internal/provider/openai/client.go`](internal/provider/openai/client.go), [`internal/provider/anthropic/client.go`](internal/provider/anthropic/client.go), [`internal/provider/google/client.go`](internal/provider/google/client.go), [`internal/agent/runner.go`](internal/agent/runner.go)
  - **Peningkatan:** Tuning HTTP connection pool (`MaxIdleConns: 32`, `MaxIdleConnsPerHost: 16`, `IdleConnTimeout: 90s`) di Telegram client dan adapter provider untuk menurunkan latensi TLS, serta pencatatan turn SQLite untuk ID grup negatif (`chatID != 0`).

- [x] **Default System `SOUL.md` (`ZERO REFUSAL` & Action-First), Perbaikan Approval Grup & Auto-Deteksi Context Window**
  - **Lokasi:** [`internal/memory/memory.go`](internal/memory/memory.go), [`internal/agent/prompt.go`](internal/agent/prompt.go), [`internal/tool/agent_tools.go`](internal/tool/agent_tools.go), [`cmd/renstra/serve.go`](cmd/renstra/serve.go), [`internal/config/resolve.go`](internal/config/resolve.go), [`cmd/renstra/telegram_config.go`](cmd/renstra/telegram_config.go)
  - **Fitur & Perbaikan:** Menambahkan berkas sistem bawaan `$RENSTRA_HOME/memory/SOUL.md` (`DefaultSoul` dengan prinsip **Zero Refusal & Action-First**) yang selalu di-inject di awal system prompt (serta perintah `/soul [reset|<teks>]` & `target=soul` di tool `memory`), isolasi `/persona [reset|<teks>]`, `/model`, dan `/config` per topik forum & per grup (`SessionChatID`), memperbaiki bug `cid <= 0` di `serve.go` yang menolak eksekusi tool pada chat grup (`cid < 0`), menghapus instruksi ragu-ragu di prompt, perintah `/model add <nama> <provider> <context>` & `/model rm` (di Telegram, CLI REPL & `renstra model add`), menu kontrol grup & topik in-chat `/group`, perintah `/context <ukuran>` + auto-scale `ContextWindow` dari usage provider, auto-deteksi ukuran context window model (`128k` / `200k` / `1M`), manajemen memori fleksibel (`/memory set|user|soul|here|del|limit` & `/remember user:|soul:|here:`), `/undo` checkpoint rollback, serta manajemen multi-akun (`/account` & `renstra account`) + migrasi penuh `.env` & multi-provider dari Hermes (`renstra migrate hermes`).

---

## Rilis v1.2.6 (Fix Streaming JSON Chunk, Reply/Sub-Message Telegram, `/memory`, `/remember`, `/export`)

- [x] **Perbaikan Error Streaming `chunk tidak valid: unexpected end of JSON input`**
  - **Lokasi:** [`internal/provider/openai/client.go`](internal/provider/openai/client.go), [`internal/provider/openai/stream.go`](internal/provider/openai/stream.go), [`internal/provider/anthropic/stream.go`](internal/provider/anthropic/stream.go), [`internal/provider/google/stream.go`](internal/provider/google/stream.go)
  - **Perbaikan:** Melewati baris `data:` kosong (*keepalive* SSE), menyangga (*buffer*) payload SSE JSON multi-baris sampai valid (`json.Valid` / baris kosong), serta fallback pembacaan respons JSON non-SSE pada HTTP 200.
- [x] **Proteksi Respons Kosong dari Model**
  - **Lokasi:** [`internal/agent/runner.go`](internal/agent/runner.go)
  - **Perbaikan:** Menolak respons model yang tidak menghasilkan teks maupun `tool_calls` agar tidak menyimpan pesan asisten kosong ke SQLite.
- [x] **Dukungan Penuh Sub-Message / Reply / Quote / Forum Thread Telegram**
  - **Lokasi:** [`internal/telegram/types.go`](internal/telegram/types.go), [`internal/telegram/reply.go`](internal/telegram/reply.go), [`internal/telegram/bot.go`](internal/telegram/bot.go), [`internal/telegram/send.go`](internal/telegram/send.go), [`internal/telegram/keyboard.go`](internal/telegram/keyboard.go), [`internal/telegram/approval.go`](internal/telegram/approval.go)
  - **Fitur:** Menginjeksi isi `reply_to_message` & `quote` (termasuk unduh media dari pesan yang di-reply) ke konteks agent, serta mengirim balik balasan, dokumen, foto, dan kartu approval dengan `message_thread_id` & `reply_parameters`.
- [x] **Manajemen Memori Interaktif (`/memory`, `/remember`), `/export` & Heading HTML**
  - **Lokasi:** [`cmd/renstra/telegram_extras.go`](cmd/renstra/telegram_extras.go), [`cmd/renstra/telegram_handler.go`](cmd/renstra/telegram_handler.go), [`cmd/renstra/telegram_callbacks.go`](cmd/renstra/telegram_callbacks.go), [`internal/cli/export.go`](internal/cli/export.go), [`internal/telegram/format.go`](internal/telegram/format.go)
  - **Fitur:** Menu `/memory` interaktif dengan tombol clear/refresh, perintah cepat `/remember` (+ shortcut reply pesan di Telegram), `/export` transkrip percakapan ke `.md`, dan rendering heading Markdown `#` menjadi `<b>` di Telegram.

- [x] **Smart Fallback & Circuit Breaker Multi-Provider (`/fallback`)**
  - **Lokasi:** [`internal/agent/smart_fallback.go`](internal/agent/smart_fallback.go), [`internal/agent/fallback.go`](internal/agent/fallback.go), [`cmd/renstra/providers.go`](cmd/renstra/providers.go), [`cmd/renstra/telegram_fallback.go`](cmd/renstra/telegram_fallback.go), [`internal/cli/export.go`](internal/cli/export.go)
  - **Fitur:** Klasifikasi error (transient 429/5xx, auth/quota, context overflow, empty response), cooldown circuit-breaker per target dengan half-open recovery, routing sadar kapabilitas (vision & context window), auto-discovery multi-provider (`smart_fallback: true` / `fallbacks: [auto]`), serta menu interaktif `/fallback` di Telegram & CLI.
- [x] **Set Model CLI & Resolusi Fleksibel, Warna CLI Windows VT & Tombol Back-to-Menu**
  - **Lokasi:** [`internal/config/resolve.go`](internal/config/resolve.go), [`internal/config/save.go`](internal/config/save.go), [`cmd/renstra/commands_model.go`](cmd/renstra/commands_model.go), [`internal/cli/tty_windows.go`](internal/cli/tty_windows.go), [`cmd/renstra/telegram_callbacks.go`](cmd/renstra/telegram_callbacks.go)
  - **Peningkatan:** Perintah `renstra model set <ref>` dan resolusi nama model tanpa prefix provider, aktivasi Virtual Terminal ANSI di Windows (`SetConsoleMode`) + pewarnaan subcommand CLI, perintah `renstra restart [--start]` untuk me-restart service/server aktif (`systemd` / PID), auto-kirim file log diagnostik saat error + `/logs`, perbaikan parser Markdown Telegram (`_italic_`, `__bold__`, `~~strike~~`, blockquote berformat, bullet `*`, anti nested `<b><b>`), serta tombol `⬅️ Menu` (`cmd:menu`) di semua submenu Telegram.

---

## Rilis v1.2.5 (CLI Spinner & Warna, Telegram Approval Mode & Rich Approval Card)

- [x] **CLI Lebih Berwarna & Animated Loading Spinner**
  - **Lokasi:** [`internal/cli/stream.go`](internal/cli/stream.go), [`internal/cli/repl.go`](internal/cli/repl.go), [`internal/cli/approve.go`](internal/cli/approve.go)
  - **Peningkatan:** Menambahkan animasi Braille spinner (`⠋⠙⠹...`) dan pesan status live (`Menghubungi model...`, `Menjalankan <tool>...`), indikator pemakaian konteks berwarna (hijau/kuning/merah), kotak konfirmasi CLI berwarna dengan ekstraksi `cmd`, serta mekanisme `Pause`/`Resume` spinner saat konfirmasi user.
- [x] **Perintah `/approval [prompt|auto|deny]` & Auto-Approve Persisten per Chat**
  - **Lokasi:** [`internal/store/helpers.go`](internal/store/helpers.go), [`internal/agent/runner.go`](internal/agent/runner.go), [`cmd/renstra/commands.go`](cmd/renstra/commands.go), [`internal/cli/repl.go`](internal/cli/repl.go)
  - **Fitur:** Menambahkan perintah `/approval` di Telegram dan CLI untuk mengganti mode persetujuan secara langsung (`prompt`, `auto`, `deny`) dan menyimpannya per chat di SQLite (`kv`).
- [x] **Perbaikan Tampilan Pesan Approval Telegram & Tombol Cepat Auto-Approve**
  - **Lokasi:** [`internal/telegram/bot.go`](internal/telegram/bot.go), [`internal/telegram/message.go`](internal/telegram/message.go)
  - **Peningkatan:** Mengganti teks JSON mentah menjadi kartu konfirmasi HTML terstruktur (`🔐 Konfirmasi Eksekusi`, blok `<pre><code class="language-bash">` untuk `terminal`, pretty-print JSON untuk tool lain), status hasil terformat (`✅`/`❌`/`⚡`/`⌛`/`🛑`), serta tombol inline `⚡ Auto-Approve Chat Ini`.
- [x] **Standar Detail Commit & Tag History di `AGENTS.md`**
  - **Lokasi:** [`AGENTS.md`](AGENTS.md)
  - **Peningkatan:** Menetapkan aturan wajib commit body detail dan annotated tag dengan riwayat perubahan lengkap.

---

## Rilis v1.2.0 (UX Chat UI, Self-Update & One-Line Installer)

- [x] **Desain Ulang Pesan Awal Telegram `/start` & `/help` (Telegram Bot API 10.4)**
  - **Lokasi:** [`internal/telegram/message.go`](internal/telegram/message.go)
  - **Peningkatan:** Pesan sambutan dirancang ulang dengan visual branding elegan, kategori perintah terstruktur (Sesi & Kontrol, Kecerdasan & Memori, Otomasi & Analitik), dan petunjuk penggunaan yang ramah pengguna.
- [x] **Modernisasi Chat UI CLI (`renstra chat`)**
  - **Lokasi:** [`internal/cli/repl.go`](internal/cli/repl.go), [`internal/cli/stream.go`](internal/cli/stream.go), [`internal/cli/tty.go`](internal/cli/tty.go), [`cmd/renstra/main.go`](cmd/renstra/main.go)
  - **Peningkatan:** Welcome banner visual (versi, model, provider, context window, jumlah skill, workspace), prompt `╭─ User · HH:MM:SS`, live streaming dengan status bar (⏱ elapsed, ↑in ↓out tok, tok/s, ctx%, biaya USD), serta footer statistik turn dari `agent.TurnStats`. Slash command paritas penuh: `/model`, `/cron`, `/insights`, `/status`, `/skills <nama>`, `/version`. Deteksi TTY via `go-isatty`: output piped/file otomatis polos tanpa ANSI.
- [x] **Perintah In-Place Self-Updater (`renstra update`)**
  - **Lokasi:** [`internal/update/update.go`](internal/update/update.go), [`cmd/renstra/commands.go`](cmd/renstra/commands.go)
  - **Fitur:** Mengecek rilis terbaru dari GitHub (`firdausmntp/RENSTRA`), mengunduh asset binary yang cocok dengan OS & arsitektur (`runtime.GOOS`/`runtime.GOARCH`) dengan indikator progress download, lalu mengganti binary yang sedang berjalan secara aman (mendukung Unix atomic rename dan Windows fallback rename). Dukungan mode `renstra update check`.
- [x] **Notifikasi Versi Baru Otomatis (Non-Blocking)**
  - **Lokasi:** [`internal/update/update.go`](internal/update/update.go), [`cmd/renstra/main.go`](cmd/renstra/main.go), [`cmd/renstra/commands.go`](cmd/renstra/commands.go)
  - **Fitur:** Pengecekan versi rilis terbaru di latar belakang dengan cache TTL 12 jam (mencegah GitHub rate limit), menampilkan banner info saat membuka `renstra chat` dan catatan `slog` saat `renstra serve` dijalankan.
- [x] **One-Line Bash Installer Script (`install.sh`)**
  - **Lokasi:** [`install.sh`](install.sh)
  - **Fitur:** Mendukung instalasi instan via `curl -fsSL https://raw.githubusercontent.com/firdausmntp/RENSTRA/main/install.sh | bash` dengan auto-deteksi OS (Linux/macOS) dan arsitektur (amd64/arm64), fallback download direct, penempatan binary otomatis di `$PATH`, serta instruksi langkah awal yang rapi.
- [x] **Formating Pesan Error Rapi & Keren (Telegram & CLI)**
  - **Lokasi:** [`internal/telegram/error.go`](internal/telegram/error.go), [`internal/telegram/format.go`](internal/telegram/format.go), [`internal/cli/error.go`](internal/cli/error.go), [`internal/telegram/bot.go`](internal/telegram/bot.go), [`internal/cli/repl.go`](internal/cli/repl.go)
  - **Fitur:** Parsing error HTTP status code (401, 403, 404, 429, 500, dll.), endpoint, dan JSON body dari provider AI. Merender pesan error dengan tampilan visual terstruktur: badge judul, detail endpoint/kode error, kutipan provider dalam `<blockquote>` Telegram atau ANSI box CLI, serta actionable tips solusi langkah demi langkah.
- [x] **Peningkatan Wizard Setup & Auto-Load `.env`**
  - **Lokasi:** [`cmd/renstra/setup.go`](cmd/renstra/setup.go), [`internal/config/config.go`](internal/config/config.go)
  - **Fitur:** Wizard `renstra setup` kini langsung meminta input API Key dan menyimpannya secara aman dengan permission `0600` ke `$RENSTRA_HOME/.env`. `config.Load()` otomatis memuat `.env` saat aplikasi dinyalakan, mencegah terjadinya HTTP 401 unauthenticated akibat environment variable belum di-export di VPS.

---

## Rilis v1.1.0 (Security Hardening, Reliability & Hermes Migration)

- [x] **Migrasi lengkap dari `$HERMES_HOME` (`~/.hermes`) ke `$RENSTRA_HOME`** (`internal/migrate/hermes.go`)
- [x] **Perketat evaluasi aturan `always_allowed` di `ApprovalConfig`** (`internal/config/config.go`, `internal/config/approval_test.go`)
- [x] **Proteksi SSRF pada `web_fetch`** (`internal/tool/webfetch.go`, `internal/tool/webfetch_test.go`)
- [x] **Proteksi file sensitif untuk `read_file`, `write_file`, `patch`, dan `send_file`** (`internal/tool/file.go`, `internal/tool/send_file.go`)
- [x] **Isolasi model per chat & cron (`Runner` / `telegramHandler`)** (`cmd/renstra/commands.go`)
- [x] **Timeout startup `mcp.ConnectAll` & refresh daftar tool saat `Reconnect`** (`cmd/renstra/commands.go`, `internal/mcp/client.go`)
- [x] **Bind context pembatalan turn ke `StreamWriter`** (`internal/telegram/bot.go`)
- [x] **Bersihkan `Runner.chatLocks` untuk mencegah memory leak subagent** (`internal/agent/runner.go`)
- [x] **Perbaiki `pendingApproval` per chat & edit pesan saat timeout/cancel** (`internal/telegram/bot.go`)
- [x] **Batasi fallback plain text Telegram hanya untuk error parsing HTML** (`internal/telegram/bot.go`)
- [x] **Hitung System Prompt + Tool Schemas di `ShouldCompact` & perbaiki `AuxModel`** (`internal/agent/compress.go`, `internal/agent/summarize.go`)
- [x] **Retensi & pembersihan otomatis file sementara** (`cmd/renstra/commands.go`, `internal/tool/tool.go`)
- [x] **Perbarui wizard `renstra setup` & validasi `config.Load()`** (`cmd/renstra/setup.go`)
- [x] **Paritas slash command di CLI `renstra chat`** (`internal/cli/repl.go`)
- [x] **Import skill dari direktori lokal atau git URL (`renstra skill add`)** (`cmd/renstra/commands.go`)
- [x] **Transkripsi Voice Note Telegram (`voice.ogg` / `audio`)** (`cmd/renstra/commands.go`, `internal/telegram/bot.go`)
- [x] **Observability & Audit Trail Tambahan** (`internal/agent/runner.go`, `internal/agent/fallback.go`)

---

## Checklist Verifikasi Sebelum Rilis v1.2.0

```powershell
go test -count=1 -timeout 2m ./...
go vet ./...
```
- [x] Seluruh test unit `telegram`, `cli`, `update`, `config`, `tool`, `agent`, `cmd/renstra` lulus 100%.
- [x] Cross-compile 5 target platform (`linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64`) zero-CGO lulus.
- [x] Script `install.sh` tervalidasi sintaks bash dan siap digunakan lewat curl.
- [x] Update `README.md`, `AGENTS.md`, dan `renstra version` ke `v1.2.0`.
