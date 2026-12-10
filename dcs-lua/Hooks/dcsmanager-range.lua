--[[
  DCS Manager - training range hook
  ---------------------------------------------------------------------------
  Scores bombing, rocket and strafing passes with MOOSE RANGE and sends one
  JSON envelope per pass to the DCS Manager backend over UDP. The same hook
  also reports S_EVENT_LAND touchdowns on a second port, even when the range
  is disabled; no MOOSE mission is required for that part.

  Install: Saved Games\DCS\Scripts\Hooks\dcsmanager-range.lua
  Config : Saved Games\DCS\Config\dcsmanager-range.cfg

  Why a hook and not a mission script: DCS loads every file in Hooks/ for every
  mission. MOOSE, however, lives in the mission scripting state. This hook
  therefore injects a small bootstrap into that state (net.dostring_in) and
  keeps polling so the next mission is picked up automatically. The mission
  state only builds the JSON; the UDP socket stays in the hook, where LuaSocket
  is available and does not depend on MissionScripting desanitisation.

  If your DCS build forbids net.dostring_in("mission", ...), copy the bootstrap
  shown in docs/range.md into your mission as a DO SCRIPT instead.
]]

do
  local function say(msg)
    if net and net.log then net.log("DCSM-RANGE: " .. tostring(msg)) end
  end

  ---------------------------------------------------------------------------
  -- Configuration
  ---------------------------------------------------------------------------
  local cfg = {
    enabled = false,
    landingEnabled = true,
    host = "127.0.0.1",
    udpPort = 5005,
    landingPort = 5006,
    range = nil,
    trainingMissions = {},
  }

  if lfs and lfs.writedir then
    local path = lfs.writedir() .. "Config/dcsmanager-range.cfg"
    local ok, chunk = pcall(loadfile, path)
    if ok and chunk then
      local env = {}
      setmetatable(env, { __index = _G })
      setfenv(chunk, env)
      local okRun, err = pcall(chunk)
      if okRun then
        if env.dcsmanager_range_enabled ~= nil then cfg.enabled = env.dcsmanager_range_enabled end
        cfg.host = env.dcsmanager_range_host or cfg.host
        cfg.udpPort = env.dcsmanager_range_udp_port or cfg.udpPort
        cfg.landingPort = env.dcsmanager_landing_udp_port or cfg.landingPort
        if env.dcsmanager_landing_enabled ~= nil then
          cfg.landingEnabled = env.dcsmanager_landing_enabled
        end
        cfg.range = env.dcsmanager_range or cfg.range
        local missions = env.dcsmanager_training_missions
        if type(missions) == "string" then missions = { missions } end
        if type(missions) == "table" then cfg.trainingMissions = missions end
      else
        say("config error: " .. tostring(err))
      end
    end
  end

  if not cfg.enabled and not cfg.landingEnabled then
    say("range and landings disabled by Config/dcsmanager-range.cfg")
    return
  end

  local socket_ok, socket = pcall(require, "socket")
  if not socket_ok then
    say("LuaSocket not found, range hook disabled")
    return
  end

  local udp = socket.udp()
  if not udp then
    say("could not create UDP socket")
    return
  end
  udp:settimeout(0)
  local connected, cerr = udp:setpeername(cfg.host, cfg.udpPort)
  if not connected and cerr ~= "already connected" then
    say("UDP connect failed: " .. tostring(cerr))
  end

  local landingUdp = socket.udp()
  if landingUdp then
    landingUdp:settimeout(0)
    local lconnected, lerr = landingUdp:setpeername(cfg.host, cfg.landingPort)
    if not lconnected and lerr ~= "already connected" then
      say("landing UDP connect failed: " .. tostring(lerr))
    end
  end

  -- Called from the mission state. Returns "ok" so the caller can tell whether
  -- the datagram left the process.
  function DCSM_RANGE_SEND(json)
    if type(json) ~= "string" or json == "" then return "empty" end
    local ok, sent, err = pcall(udp.send, udp, json)
    if not ok or not sent then
      say("UDP send failed: " .. tostring(err or sent))
      return "error"
    end
    return "ok"
  end

  function DCSM_LANDING_SEND(json)
    if type(json) ~= "string" or json == "" then return "empty" end
    if not landingUdp then return "no-socket" end
    local ok, sent, err = pcall(landingUdp.send, landingUdp, json)
    if not ok or not sent then
      say("landing UDP send failed: " .. tostring(err or sent))
      return "error"
    end
    return "ok"
  end

  ---------------------------------------------------------------------------
  -- Configuration -> Lua literal for the injected bootstrap
  ---------------------------------------------------------------------------
  local function luaValue(v)
    local t = type(v)
    if t == "string" then
      return string.format("%q", v)
    elseif t == "number" or t == "boolean" then
      return tostring(v)
    elseif t == "table" then
      local parts = {}
      for k, value in pairs(v) do
        local key
        if type(k) == "string" then
          key = "[" .. string.format("%q", k) .. "]"
        else
          key = "[" .. tostring(k) .. "]"
        end
        parts[#parts + 1] = key .. "=" .. luaValue(value)
      end
      return "{" .. table.concat(parts, ",") .. "}"
    end
    return "nil"
  end

  ---------------------------------------------------------------------------
  -- Mission-state bootstrap
  ---------------------------------------------------------------------------
  local BOOTSTRAP = [==[
local CFG = __CFG__

local rangeCfg = CFG.range or {}
local targets = rangeCfg.targets or {}

local function sanitize(s)
  return (tostring(s or ""):gsub("[^%w_-]", "_"))
end

local missionName = (env and env.mission and env.mission.name)
  or (Sim and Sim.getMissionName and Sim.getMissionName()) or "Mission"
local theatre = (env and env.mission and env.mission.theatre) or ""
local missionStart = math.floor(timer.getAbsTime())

-- A mission is a training mission when it sets DCSM_TRAINING = true (MISSION
-- START -> DO SCRIPT) or when its name matches dcsmanager_training_missions.
-- Exact match is case-insensitive; an entry ending in * is a prefix match.
local function isTrainingMission()
  if _G.DCSM_TRAINING == true then return true end
  local name = string.lower(tostring(missionName or ""))
  for _, pattern in ipairs(CFG.trainingMissions or {}) do
    local p = string.lower(tostring(pattern))
    if p ~= "" then
      if p:sub(-1) == "*" then
        if name:sub(1, #p - 1) == p:sub(1, -2) then return true end
      elseif name == p then
        return true
      end
    end
  end
  return false
end

-- The GUI hook passes a wall-clock UID. Mission time restarts at zero on every
-- mission, so using it alone made two different missions share a session and
-- their seq numbers collide.
local sessionUID = CFG.sessionUid or string.format("range-%d-%s", missionStart, sanitize(rangeCfg.name or missionName))
local seq = 0

local function targetFor(name)
  for _, t in ipairs(targets) do
    if t.name == name then return t end
  end
  return nil
end

-- MOOSE gives a bearing (radial) and a distance, not impact coordinates.
-- A flat-earth approximation is accurate enough for a map pin and for SRS
-- line-of-sight over a few kilometres.
local function impactCoordinate(t, radial, distance)
  if not t or not t.lat or not t.lng then return nil, nil end
  local rad = math.rad(radial or 0)
  local lat = t.lat + (distance * math.cos(rad)) / 111320
  local cosLat = math.max(0.1, math.cos(math.rad(t.lat)))
  local lng = t.lng + (distance * math.sin(rad)) / (111320 * cosLat)
  return lat, lng
end

local function send(payload, port)
  local targetPort = port or CFG.udpPort or 5005
  local bridge = "DCSM_RANGE_SEND"
  if CFG.landingPort and targetPort == CFG.landingPort then bridge = "DCSM_LANDING_SEND" end
  local ok, json = pcall(net.lua2json, payload)
  if not ok or not json then return end
  -- Preferred path: the GUI hook owns the UDP socket.
  if net and net.dostring_in then
    local quoted = string.format("%q", json)
    local okBridge, result = pcall(net.dostring_in, "gui", "return " .. bridge .. "(" .. quoted .. ")")
    if okBridge and result == "ok" then return end
  end
  -- Fallback for builds where the GUI bridge is unavailable.
  local socketOk, socket = pcall(require, "socket")
  if socketOk and socket then
    local udp = socket.udp()
    if udp then
      pcall(udp.setpeername, udp, CFG.host or "127.0.0.1", targetPort)
      pcall(udp.send, udp, json)
      pcall(udp.close, udp)
    end
  end
end

-- Landing scores: S_EVENT_LAND fires on touchdown. This runs even when the
-- range is disabled or MOOSE is absent; MOOSE only improves roll/pitch/speed.
if CFG.landingEnabled ~= false and not _G.DCSM_LANDING_READY
  and world and world.addEventHandler and world.event and world.event.S_EVENT_LAND then
  local landingSeq = 0
  local lastLandingAt = {}
  world.addEventHandler({
    onEvent = function(e)
      if not e or e.id ~= world.event.S_EVENT_LAND or not e.initiator then return end
      local okPlayer, player = pcall(e.initiator.getPlayerName, e.initiator)
      if not okPlayer or not player or player == "" then return end

      local unitName = nil
      pcall(function() unitName = e.initiator:getName() end)
      local u = nil
      if UNIT and unitName then u = UNIT:FindByName(unitName) end

      local velocity = nil
      if u then
        velocity = u:GetVelocityVec3()
      else
        pcall(function() velocity = e.initiator:getVelocity() end)
      end
      local sink = 0
      if velocity and velocity.y then sink = -velocity.y end

      local roll, pitch, speed = 0, 0, 0
      local oriented = false
      if u then
        roll = u:GetRoll() or 0
        pitch = u:GetPitch() or 0
        speed = u:GetVelocityMPS() or 0
        oriented = true
      end
      if not oriented then
        -- Plain DCS API fallback when MOOSE is not loaded.
        local pos = nil
        pcall(function() pos = e.initiator:getPosition() end)
        if pos and pos.x and pos.z then
          pitch = math.deg(math.asin(math.max(-1, math.min(1, pos.x.y or 0))))
          local cp = { x = -pos.x.z, y = 0, z = pos.x.x }
          local dot = cp.x * pos.z.x + cp.z * pos.z.z
          local norm = math.sqrt(cp.x * cp.x + cp.z * cp.z) *
            math.sqrt(pos.z.x * pos.z.x + pos.z.y * pos.z.y + pos.z.z * pos.z.z)
          if norm > 0 then
            roll = math.deg(math.acos(math.max(-1, math.min(1, dot / norm))))
            if pos.z.y > 0 then roll = -roll end
          end
        end
        if velocity then
          speed = math.sqrt((velocity.x or 0) ^ 2 + (velocity.y or 0) ^ 2 + (velocity.z or 0) ^ 2)
        end
      end

      local aircraft = ""
      pcall(function() aircraft = e.initiator:getTypeName() end)
      local airfield = e.placeDisplayName or e.place or ""
      if type(airfield) ~= "string" then airfield = tostring(airfield) end
      local now = timer.getAbsTime()
      -- Bounce detection is per aircraft: a formation landing must not mark
      -- the second pilot as bounced.
      local landingKey = unitName or player
      local previous = lastLandingAt[landingKey]
      local bounced = previous and ((now - previous) <= 5) or false
      lastLandingAt[landingKey] = now
      landingSeq = landingSeq + 1
      send({
        type = "landing",
        session = {
          uid = sessionUID,
          name = missionName,
          theatre = theatre,
          aircraft = aircraft,
          pilot = player,
          callsign = player,
          startedAt = CFG.startedAt,
          training = isTrainingMission(),
        },
        landing = {
          uid = "landing-" .. sessionUID .. "-" .. landingSeq,
          aircraft = aircraft,
          pilot = player,
          callsign = player,
          airfield = airfield,
          sinkMps = sink,
          rollDeg = roll,
          pitchDeg = pitch,
          speedMps = speed,
          bounced = bounced,
        },
      }, CFG.landingPort)
    end,
  })
  _G.DCSM_LANDING_READY = true
end

if not CFG.enabled then return "ok" end
if _G.DCSM_RANGE_READY then return "ok" end
if not (MOOSE and RANGE and COORDINATE) then return "no-moose" end
if #targets == 0 then return "no-targets" end

local function mapQuality(q)
  if not q then return nil end
  q = string.upper(tostring(q))
  if q == "SHACK" or q == "EXCELLENT" then return "excellent" end
  if q == "GOOD" then return "good" end
  if q == "INEFFECTIVE" then return "fair" end
  if q == "POOR" then return "poor" end
  return nil
end

local function classifyWeapon(name)
  local n = string.lower(tostring(name or ""))
  if n:find("rocket") or n:find("nurs") or n:find("hvar") or n:find("hydra")
    or n:find("s%-8") or n:find("s%-13") or n:find("s%-24") or n:find("s%-25")
    or n:find("b%-8") or n:find("b%-13") then
    return "rocket"
  end
  if n:find("missile") or n:find("aim%-") or n:find("agm%-") or n:find("kh%-")
    or n:find("maverick") or n:find("harm") then
    return nil
  end
  return "bomb"
end

local range = RANGE:New(rangeCfg.name or "DCSM Range")
if rangeCfg.center and rangeCfg.center.lat and rangeCfg.center.lng then
  range:SetRangeLocation(COORDINATE:NewFromLLDD(rangeCfg.center.lat, rangeCfg.center.lng))
end
-- RANGE expects kilometres here, while the config file stays in metres.
range:SetRangeRadius((rangeCfg.radius or 3000) / 1000)
range:SetScoreBombDistance(rangeCfg.scoreDistanceM or 1000)
range:TrackBombsON()
if rangeCfg.trackRockets ~= false then
  range:TrackRocketsON()
else
  range:TrackRocketsOFF()
end
range:TrackMissilesOFF()

for _, t in ipairs(targets) do
  if t.lat and t.lng then
    range:AddBombingTargetCoordinate(
      COORDINATE:NewFromLLDD(t.lat, t.lng),
      t.name or "Target",
      t.goodHitM or rangeCfg.goodHitM or 50)
  end
end

for _, pit in ipairs(rangeCfg.strafePits or {}) do
  pcall(function()
    range:AddStrafePit(
      pit.targets, pit.boxLength, pit.boxWidth, pit.heading,
      pit.inverseHeading, pit.goodPass, pit.foulLine)
  end)
end

function range:OnAfterImpact(From, Event, To, result)
  if not result then return end
  local kind = classifyWeapon(result.weapon)
  if not kind then return end
  seq = seq + 1
  local target = targetFor(result.name)
  local lat, lng = impactCoordinate(target, result.radial, result.distance)
  send({
    type = "range_pass",
    session = {
      uid = sessionUID,
      name = missionName,
      theatre = theatre,
      aircraft = result.airframe,
      pilot = result.player,
      callsign = result.player,
      startedAt = CFG.startedAt,
      training = isTrainingMission(),
    },
    pass = {
      seq = seq,
      weaponKind = kind,
      weaponName = result.weapon,
      aircraft = result.airframe,
      pilot = result.player,
      callsign = result.player,
      rangeName = result.rangename,
      targetName = result.name,
      targetLat = target and target.lat or nil,
      targetLng = target and target.lng or nil,
      impactLat = lat,
      impactLng = lng,
      distanceM = result.distance or 0,
      bearingDeg = result.radial or 0,
      headingDeg = result.attackHdg or 0,
      altReleaseM = result.attackAlt and (result.attackAlt * 0.3048) or nil,
      iasReleaseMs = result.attackVel and (result.attackVel * 0.514444) or nil,
      quality = mapQuality(result.quality),
      missionTimeS = result.time or 0,
    },
  })
end

function range:OnAfterStrafeResult(From, Event, To, player, result)
  if not result then return end
  seq = seq + 1
  local target = targetFor(result.name)
  send({
    type = "range_pass",
    session = {
      uid = sessionUID,
      name = missionName,
      theatre = theatre,
      aircraft = result.airframe,
      pilot = result.player,
      callsign = result.player,
      startedAt = CFG.startedAt,
      training = isTrainingMission(),
    },
    pass = {
      seq = seq,
      weaponKind = "gun",
      weaponName = "canon",
      aircraft = result.airframe,
      pilot = result.player,
      callsign = result.player,
      rangeName = result.rangename,
      targetName = result.name,
      targetLat = target and target.lat or nil,
      targetLng = target and target.lng or nil,
      roundsFired = result.roundsFired or 0,
      roundsHit = result.roundsHit or 0,
      hitPct = result.strafeAccuracy or 0,
      valid = not result.invalid,
      quality = result.invalid and "miss" or nil,
      missionTimeS = result.time or 0,
    },
  })
end

range:Start()
_G.DCSM_RANGE_READY = true
return "ok"
]==]

  local lastFailure = ""
  local function inject()
    if not (net and net.dostring_in) then return "no-bridge" end
    -- A fresh wall-clock UID per injection attempt: the bootstrap only uses it
    -- when it actually creates a RANGE (a new mission), so polling the same
    -- mission does not change an existing session.
    local now = os.time()
    local injected = {
      enabled = cfg.enabled,
      landingEnabled = cfg.landingEnabled,
      host = cfg.host,
      udpPort = cfg.udpPort,
      landingPort = cfg.landingPort,
      range = cfg.range,
      trainingMissions = cfg.trainingMissions,
      sessionUid = string.format("range-%d", now),
      startedAt = now * 1000,
    }
    local source = BOOTSTRAP:gsub("__CFG__", function()
      return luaValue(injected)
    end)
    local ok, result = pcall(net.dostring_in, "mission", source)
    if not ok then
      -- Do not flood dcs.log while sitting in the main menu: log only when the
      -- failure reason changes.
      local msg = tostring(result)
      if msg ~= lastFailure then
        lastFailure = msg
        say("injection failed: " .. msg)
      end
      return "error"
    end
    lastFailure = ""
    if result ~= "ok" then
      -- "no-moose" and "no-targets" are expected until a suitable mission is
      -- running; logging every poll would flood dcs.log.
      return tostring(result)
    end
    return "ok"
  end

  -- Hooks have no timer API. The manager's own hook calls this global from its
  -- onSimulationFrame callback; it throttles itself to one injection every
  -- 15 seconds, which is enough to notice a mission change or a late MOOSE load.
  local started = false
  local nextPoll = 0
  function DCSM_RANGE_POLL()
    local now = os.time()
    if now < nextPoll then return end
    nextPoll = now + 15
    local result = inject()
    if result == "ok" and not started then
      started = true
      if cfg.enabled then
        say("MOOSE RANGE bootstrap accepted")
      else
        say("landing capture active (range disabled)")
      end
    end
  end

  -- Also try once at load, so a hook reloaded during a running mission starts
  -- immediately instead of waiting for the next frame callback.
  pcall(DCSM_RANGE_POLL)
end
