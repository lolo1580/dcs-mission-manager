-- DCS Manager - native exporter transport (hook / GUI state)
--
-- The mission-state tracker cannot open a socket reliably. This hook owns one
-- LuaSocket and exposes DCSM_EXPORT_SEND(json), called through
-- net.dostring_in("gui", ...) by Missions/dcsmanager-export.lua.
--
-- Install: Saved Games\DCS\Scripts\Hooks\dcsmanager-export.lua
-- Config : Saved Games\DCS\Config\dcsmanager-export.cfg

do
  local host, udpPort = "127.0.0.1", 5007
  local enabled = true

  local function log(msg)
    if net and net.log then net.log("DCSM-EXPORT: " .. tostring(msg)) end
  end

  if lfs and lfs.writedir then
    local path = lfs.writedir() .. "Config/dcsmanager-export.cfg"
    local ok, chunk = pcall(loadfile, path)
    if ok and chunk then
      local env = {}
      setmetatable(env, { __index = _G })
      setfenv(chunk, env)
      pcall(chunk)
      host = env.dcsmanager_export_host or host
      udpPort = env.dcsmanager_export_udp_port or udpPort
      if env.dcsmanager_export_enabled ~= nil then enabled = env.dcsmanager_export_enabled end
    end
  end

  local socketOk, socket = pcall(require, "socket")
  if not socketOk then
    log("LuaSocket not found, exporter transport disabled")
    enabled = false
  end

  local conn
  local failures = 0

  function DCSM_EXPORT_SEND(json)
    if not enabled then return "disabled" end
    if type(json) ~= "string" or #json == 0 then return "empty" end
    if #json > 7000 then
      log("batch too large (" .. tostring(#json) .. " bytes), dropped")
      return "too-large"
    end
    if not conn then
      conn = socket.udp()
      if not conn then return "no-udp" end
      local ok, connected = pcall(conn.setpeername, conn, host, udpPort)
      if not ok or not connected then
        pcall(conn.close, conn)
        conn = nil
        if failures < 3 then log("connect failed (" .. host .. ":" .. tostring(udpPort) .. ")") end
        failures = failures + 1
        return "connect"
      end
    end
    local ok, sent, err = pcall(conn.send, conn, json)
    if not ok or not sent then
      if failures < 3 then log("send failed: " .. tostring(err or sent)) end
      failures = failures + 1
      pcall(conn.close, conn)
      conn = nil
      return "error"
    end
    failures = 0
    return "ok"
  end

  log("transport active -> " .. host .. ":" .. tostring(udpPort))
end
