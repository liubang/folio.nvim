-- server.lua — Go sidecar process lifecycle management.

local M = {}

---@class folio.ServerHandle
---@field job_id    integer|nil
---@field port      integer
---@field ready     boolean
---@field stopping  boolean
---@field pending   (fun(port: integer|nil, err: string|nil))[]

---@type folio.ServerHandle | nil
local active_server = nil

---@type (fun())[]
local exit_listeners = {}

--- on_exit registers a listener invoked whenever the sidecar process exits
--- (including unexpected crashes), allowing callers like buffer.lua to reset
--- attached state cleanly.
---@param cb fun()
function M.on_exit(cb)
  table.insert(exit_listeners, cb)
end

---@param handle folio.ServerHandle
---@param port integer|nil
---@param err string|nil
local function flush_pending(handle, port, err)
  local callbacks = handle.pending
  handle.pending = {}
  for _, cb in ipairs(callbacks) do
    cb(port, err)
  end
end

--- start(callback) launches the Go sidecar binary as a job and reads its
--- announced port from stdout. Concurrent callers during startup are queued
--- and notified together once the port is announced (or on failure).
---@param callback fun(port: integer|nil, err: string|nil)
function M.start(callback)
  if active_server then
    if active_server.ready and active_server.port > 0 then
      callback(active_server.port, nil)
      return
    end
    -- Sidecar is currently starting: queue this caller instead of passing port=0.
    table.insert(active_server.pending, callback)
    return
  end

  local config = require("folio").config
  local cmd = { config.binary, "-port", tostring(config.port) }

  -- Accumulate stdout data to handle partial chunks.
  local stdout_buf = ""

  ---@type folio.ServerHandle
  local handle = {
    job_id = nil,
    port = 0,
    ready = false,
    stopping = false,
    pending = { callback },
  }
  active_server = handle

  local job_id = vim.fn.jobstart(cmd, {
    on_stdout = function(_, data)
      if handle.ready or handle.stopping then
        return
      end
      stdout_buf = stdout_buf .. table.concat(data, "\n")
      local port_str = stdout_buf:match("PORT:(%d+)")
      if port_str then
        handle.port = tonumber(port_str)
        handle.ready = true
        flush_pending(handle, handle.port, nil)
      end
    end,
    on_stderr = function(_, data)
      if handle.stopping then
        return
      end
      for _, line in ipairs(data) do
        if line ~= "" then
          vim.notify("[folio] " .. line, vim.log.levels.ERROR)
        end
      end
    end,
    on_exit = function(_, code)
      local was_active = (active_server == handle)
      if was_active then
        active_server = nil
      end

      if not handle.ready then
        flush_pending(
          handle,
          nil,
          "folio backend exited before announcing a port (code " .. tostring(code) .. ")"
        )
      elseif code and code ~= 0 and not handle.stopping then
        vim.notify("[folio] backend exited with code " .. code, vim.log.levels.ERROR)
      end

      if was_active and not handle.stopping then
        for _, listener in ipairs(exit_listeners) do
          pcall(listener)
        end
      end
    end,
  })

  if job_id <= 0 then
    active_server = nil
    flush_pending(handle, nil, "failed to start folio binary: " .. tostring(config.binary))
    return
  end

  handle.job_id = job_id

  -- Timeout: if this exact server handle doesn't announce a port within 5s, fail.
  vim.defer_fn(function()
    if active_server == handle and not handle.ready then
      flush_pending(handle, nil, "folio did not announce a port within 5 seconds")
      M.stop()
    end
  end, 5000)
end

--- stop terminates the Go sidecar process.
function M.stop()
  if not active_server then
    return
  end
  local handle = active_server
  handle.stopping = true
  active_server = nil

  if not handle.ready then
    flush_pending(handle, nil, "folio server stopped before ready")
  end
  if handle.job_id and handle.job_id > 0 then
    vim.fn.jobstop(handle.job_id)
  end
end

--- port returns the TCP port of the active server, or nil.
---@return integer|nil
function M.port()
  return active_server and active_server.ready and active_server.port or nil
end

--- is_running returns true if the sidecar is alive.
---@return boolean
function M.is_running()
  return active_server ~= nil
    and active_server.job_id ~= nil
    and active_server.job_id > 0
end

--- _raw_job_id returns the vim job id for chansend, or nil.
---@return integer|nil
function M._raw_job_id()
  return active_server and active_server.job_id
end

return M
