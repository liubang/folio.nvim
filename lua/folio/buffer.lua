-- buffer.lua — Buffer-level event handling: attach, content sync, cursor sync.

local M = {}

local encode = vim.json.encode

---@class folio.BufferState
---@field bufnr            integer
---@field attached         boolean
---@field content_timer    uv.uv_timer_t | nil   debounce timer for content updates
---@field cursor_timer     uv.uv_timer_t | nil   debounce timer for cursor updates
---@field autocmd_ids      integer[]              autocmd IDs for cleanup

---@type table<integer, folio.BufferState>
local buffers = {}

local exit_hook_registered = false

local function ensure_exit_hook()
  if exit_hook_registered then
    return
  end
  exit_hook_registered = true
  require("folio.server").on_exit(function()
    M._reset_all()
  end)
end

--- open starts the Go sidecar (if needed), attaches to the current buffer, and
--- opens the preview URL in the browser.
---@param opts? { auto?: boolean }
function M.open(opts)
  local bufnr = vim.api.nvim_get_current_buf()
  local config = require("folio").config
  if not vim.tbl_contains(config.filetypes, vim.bo[bufnr].filetype) then
    if not (opts and opts.auto) then
      vim.notify("[folio] not a markdown buffer", vim.log.levels.WARN)
    end
    return
  end

  if opts and opts.auto and M.is_open(bufnr) then
    return
  end

  ensure_exit_hook()

  local server = require("folio.server")
  server.start(function(port, err)
    if err then
      vim.notify("[folio] " .. err, vim.log.levels.ERROR)
      return
    end

    if not port or port == 0 then
      vim.notify("[folio] invalid port", vim.log.levels.ERROR)
      return
    end

    if not vim.api.nvim_buf_is_valid(bufnr) then
      return
    end

    -- If auto-triggered concurrently and another call already attached, avoid
    -- opening a duplicate browser tab.
    if opts and opts.auto and M.is_open(bufnr) then
      return
    end

    -- Attach (and push initial render to the sidecar) before launching the
    -- browser so cached content is ready as soon as the WebSocket connects.
    local already_attached = M.is_open(bufnr)
    M._attach(bufnr)
    if already_attached then
      M._send_content(bufnr)
    end

    local url = "http://127.0.0.1:" .. port .. "/preview/?bufnr=" .. bufnr
    M._open_browser(url)
  end)
end

--- close detaches from the current buffer and stops the sidecar if no buffers remain.
function M.close()
  local bufnr = vim.api.nvim_get_current_buf()
  M._detach(bufnr, true)

  if vim.tbl_count(buffers) == 0 then
    require("folio.server").stop()
  end
end

--- close_all detaches all active buffers and stops the sidecar.
function M.close_all()
  local active = {}
  for bufnr, _ in pairs(buffers) do
    table.insert(active, bufnr)
  end
  for _, bufnr in ipairs(active) do
    M._detach(bufnr, true)
  end
  require("folio.server").stop()
end

--- _reset_all cleans up all local buffer state without notifying the sidecar
--- (called when the sidecar process has already exited unexpectedly).
function M._reset_all()
  local active = {}
  for bufnr, _ in pairs(buffers) do
    table.insert(active, bufnr)
  end
  for _, bufnr in ipairs(active) do
    M._detach(bufnr, false)
  end
end

--- is_open returns true if bufnr (default: current buffer) has an active preview.
---@param bufnr? integer
---@return boolean
function M.is_open(bufnr)
  bufnr = bufnr or vim.api.nvim_get_current_buf()
  return buffers[bufnr] ~= nil and buffers[bufnr].attached
end

--- _attach registers buffer change, cursor-move, and lifecycle cleanup callbacks.
---@param bufnr integer
function M._attach(bufnr)
  if buffers[bufnr] and buffers[bufnr].attached then
    return
  end

  local config = require("folio").config
  local state = { bufnr = bufnr, attached = true, autocmd_ids = {} }
  buffers[bufnr] = state

  -- nvim_buf_attach for efficient incremental content tracking.
  -- Return true from callback to auto-detach when buffer is no longer tracked.
  vim.api.nvim_buf_attach(bufnr, false, {
    on_lines = function()
      if not buffers[bufnr] then
        return true -- detach this callback
      end
      M._debounce(bufnr, "content_timer", function()
        M._send_content(bufnr)
      end, config.debounce_ms)
    end,
    on_detach = function()
      vim.schedule(function()
        M._on_buf_closed(bufnr)
      end)
    end,
  })

  -- Cursor-move and buffer-lifecycle autocmds (one group per buffer).
  local group = vim.api.nvim_create_augroup("FolioBuf" .. bufnr, { clear = true })
  local cursor_id = vim.api.nvim_create_autocmd({ "CursorMoved", "CursorMovedI" }, {
    group = group,
    buffer = bufnr,
    callback = function()
      M._debounce(bufnr, "cursor_timer", function()
        M._send_cursor(bufnr)
      end, 50)
    end,
  })
  local close_id = vim.api.nvim_create_autocmd({ "BufDelete", "BufWipeout" }, {
    group = group,
    buffer = bufnr,
    callback = function()
      M._on_buf_closed(bufnr)
    end,
  })
  table.insert(state.autocmd_ids, cursor_id)
  table.insert(state.autocmd_ids, close_id)

  -- Send initial content immediately.
  M._send_content(bufnr)
end

--- _on_buf_closed cleans up state when a tracked buffer is deleted/wiped, and
--- stops the sidecar if no tracked buffers remain.
---@param bufnr integer
function M._on_buf_closed(bufnr)
  if not buffers[bufnr] then
    return
  end
  M._detach(bufnr, true)
  if vim.tbl_count(buffers) == 0 then
    require("folio.server").stop()
  end
end

--- _detach removes buffer listeners and cleans up resources.
---@param bufnr integer
---@param notify_server? boolean  whether to send buffer_closed to the sidecar (default: true)
function M._detach(bufnr, notify_server)
  local state = buffers[bufnr]
  if not state then
    return
  end

  -- Clear entry first so concurrent callbacks see detached state immediately.
  buffers[bufnr] = nil

  -- Cancel any pending debounce timers.
  M._close_timer(state, "content_timer")
  M._close_timer(state, "cursor_timer")

  -- Remove the augroup (also removes all autocmds in it).
  pcall(vim.api.nvim_del_augroup_by_name, "FolioBuf" .. bufnr)

  if notify_server ~= false then
    M._send_buffer_closed(bufnr)
  end
end

--- _close_timer stops and closes the uv timer stored under state[field], if any.
---@param state table   a folio.BufferState
---@param field string  field name holding the uv_timer_t
function M._close_timer(state, field)
  local timer = state[field]
  if not timer then
    return
  end
  timer:stop()
  if not timer:is_closing() then
    timer:close()
  end
  state[field] = nil
end

--- _debounce (re)starts a timer stored under buffers[bufnr][timer_field],
--- invoking callback (wrapped in vim.schedule) after delay_ms of inactivity.
---@param bufnr       integer
---@param timer_field string  field name in the buffer state table
---@param callback    fun()
---@param delay_ms    integer
function M._debounce(bufnr, timer_field, callback, delay_ms)
  local state = buffers[bufnr]
  if not state then
    return
  end

  if not state[timer_field] then
    state[timer_field] = vim.uv.new_timer()
  else
    state[timer_field]:stop()
  end
  state[timer_field]:start(delay_ms, 0, function()
    vim.schedule(callback)
  end)
end

--- _get_cursor_line returns the 1-based cursor line for bufnr, preferring the
--- currently focused window when the same buffer is shown in multiple splits.
---@param bufnr integer
---@return integer|nil
function M._get_cursor_line(bufnr)
  if vim.api.nvim_get_current_buf() == bufnr then
    return vim.api.nvim_win_get_cursor(vim.api.nvim_get_current_win())[1]
  end
  local winid = vim.fn.bufwinid(bufnr)
  if winid and winid ~= -1 then
    return vim.api.nvim_win_get_cursor(winid)[1]
  end
  return nil
end

--- _send_content reads the full buffer content and sends it to the Go sidecar.
---@param bufnr integer
function M._send_content(bufnr)
  if not vim.api.nvim_buf_is_valid(bufnr) then
    M._on_buf_closed(bufnr)
    return
  end

  local lines = vim.api.nvim_buf_get_lines(bufnr, 0, -1, false)
  local content = table.concat(lines, "\n")

  -- Resolve the file's directory for relative-path assets (images, etc.),
  -- and its base name for the browser tab title.
  local filepath = vim.api.nvim_buf_get_name(bufnr)
  local work_dir = ""
  local filename = ""
  if filepath and filepath ~= "" then
    work_dir = vim.fn.fnamemodify(filepath, ":h")
    filename = vim.fn.fnamemodify(filepath, ":t")
  end

  local cursor_line = M._get_cursor_line(bufnr) or 1

  local ok, msg = pcall(encode, {
    event = "content_changed",
    bufnr = bufnr,
    content = content,
    cursor_line = cursor_line,
    work_dir = work_dir,
    filename = filename,
  })
  if not ok then
    vim.notify("[folio] JSON encode error: " .. tostring(msg), vim.log.levels.ERROR)
    return
  end

  M._send(msg)
end

--- _send_cursor sends cursor position to the Go sidecar.
---@param bufnr integer
function M._send_cursor(bufnr)
  local cursor_line = M._get_cursor_line(bufnr)
  if not cursor_line then
    return
  end
  local ok, msg = pcall(encode, {
    event = "cursor_moved",
    bufnr = bufnr,
    cursor_line = cursor_line,
  })
  if not ok then
    vim.notify("[folio] JSON encode error: " .. tostring(msg), vim.log.levels.ERROR)
    return
  end
  M._send(msg)
end

--- _send writes a JSON message to the Go sidecar's stdin.
---@param msg string
function M._send(msg)
  local server = require("folio.server")
  local job_id = server._raw_job_id and server._raw_job_id()
  if not job_id then
    vim.notify("[folio] chansend skipped: no job_id", vim.log.levels.DEBUG)
    return
  end
  local ok = vim.fn.chansend(job_id, msg .. "\n")
  if ok == 0 then
    vim.notify("[folio] chansend FAILED for job_id=" .. job_id, vim.log.levels.ERROR)
  end
end

--- _send_buffer_closed notifies the Go sidecar to release state for a buffer.
---@param bufnr integer
function M._send_buffer_closed(bufnr)
  local ok, msg = pcall(encode, {
    event = "buffer_closed",
    bufnr = bufnr,
  })
  if not ok then
    return
  end
  M._send(msg)
end

--- _open_browser opens the given URL in the system browser.
---@param url string
function M._open_browser(url)
  if vim.ui and vim.ui.open then
    vim.ui.open(url)
    return
  end
  if vim.fn.has("mac") == 1 then
    vim.fn.jobstart({ "open", url }, { detach = true })
  elseif vim.fn.has("win32") == 1 then
    vim.fn.jobstart({ "cmd", "/c", "start", "", url }, { detach = true })
  else
    vim.fn.jobstart({ "xdg-open", url }, { detach = true })
  end
end

return M
