--[[
  DCS Manager - training range mission script (DO SCRIPT)
  ---------------------------------------------------------------------------
  Scores bombing, rocket and strafing passes with MOOSE RANGE and sends one
  JSON envelope per pass to DCS Manager over UDP (default 127.0.0.1:5005).

  Use this file as a mission trigger: MISSION START -> DO SCRIPT FILE, or paste
  it into a DO SCRIPT. It replaces the global hook for this mission: do not run
  both at once, or two RANGE objects will score the same pass.

  Edit CONFIG below (coordinates in decimal degrees, distances in metres).
  Set DCSM_TRAINING = true in the mission state, or add the mission name to
  CONFIG.trainingMissions, so SRS can restrict itself to training missions.
  Exact MOOSE handler signatures:
    function range:OnAfterImpact(From, Event, To, result, player)
    function range:OnAfterStrafeResult(From, Event, To, player, result)
]]

do
  -- DCSM_RANGE_CONFIG is set by a generated mission (see docs/missions.md).
  -- Without it the defaults below are used by hand-placed mission scripts.
  local CONFIG = _G.DCSM_RANGE_CONFIG or {
    enabled = true,
    host = "127.0.0.1",
    port = 5005,
    landingPort = 5006,

    -- Missions whose name matches one of these entries are training missions.
    -- Exact match, case-insensitive; append * for a prefix match. The
    -- DCSM_TRAINING = true flag in the mission also marks it as training.
    trainingMissions = {
      -- "Training Mission",
      -- "Weapons Practice*",
    },

    name = "Practice Range",
    center = { lat = 42.300000, lng = 41.700000 },
    radius = 3000,          -- metres (converted to km for MOOSE)
    goodHitM = 50,
    scoreDistanceM = 1000,
    trackRockets = true,

    targets = {
      { name = "Target 1", lat = 42.301000, lng = 41.701000 },
      -- { name = "Target 2", lat = 42.302000, lng = 41.702000, goodHitM = 30 },
    },

    strafePits = {
      -- { targets = { "Strafe Target 1" }, boxLength = 1000, boxWidth = 300,
      --   heading = 0, inverseHeading = false, goodPass = 20, foulLine = 100 },
    },
  }

  local function say(msg)
    if env and env.info then env.info("DCSM-RANGE: " .. tostring(msg)) end
  end

  if not CONFIG.enabled then
    say("disabled in the mission script")
    return
  end
  if not (MOOSE and RANGE and COORDINATE) then
    say("MOOSE/RANGE is not loaded; mission script inactive")
    return
  end

  ---------------------------------------------------------------------------
  -- Transport
  ---------------------------------------------------------------------------
  local socketOk, socket = pcall(require, "socket")
  local fallbackWarned = false

  local function wallNow()
    -- os.time() is available in the GUI state even when the mission state is
    -- sanitised. The hook exposes DCSM_RANGE_SEND and can also return the clock.
    if net and net.dostring_in then
      local ok, value = pcall(net.dostring_in, "gui", "return tostring(os.time())")
      if ok and tonumber(value) then return tonumber(value) end
    end
    return nil
  end

  local function sendJson(payload, port)
    local targetPort = port or CONFIG.port
    local bridge = "DCSM_RANGE_SEND"
    if targetPort == CONFIG.landingPort then bridge = "DCSM_LANDING_SEND" end
    local ok, json = pcall(net.lua2json, payload)
    if not ok or not json then
      say("net.lua2json unavailable")
      return false
    end
    if socketOk and socket then
      local udp = socket.udp()
      if udp then
        udp:settimeout(0)
        local okConnect, connected, cerr = pcall(udp.setpeername, udp, CONFIG.host, targetPort)
        if okConnect and connected then
          local okSend, sent, serr = pcall(udp.send, udp, json)
          pcall(udp.close, udp)
          if okSend and sent then return true end
          say("UDP send failed: " .. tostring(serr or sent))
        else
          pcall(udp.close, udp)
          say("UDP connect failed: " .. tostring(cerr or connected))
        end
      end
    end
    -- Fallback: the global hook owns a LuaSocket in the GUI state.
    if net and net.dostring_in then
      local quoted = string.format("%q", json)
      local okBridge, result = pcall(net.dostring_in, "gui",
        "return " .. bridge .. "(" .. quoted .. ")")
      if okBridge and result == "ok" then return true end
    end
    if not fallbackWarned then
      fallbackWarned = true
      say("no UDP transport available (install Hooks/dcsmanager-range.lua or desanitise LuaSocket)")
    end
    return false
  end

  ---------------------------------------------------------------------------
  -- Shared helpers
  ---------------------------------------------------------------------------
  local function sanitize(s)
    return (tostring(s or ""):gsub("[^%w_-]", "_"))
  end

  local missionName = (env and env.mission and env.mission.name)
    or (Sim and Sim.getMissionName and Sim.getMissionName()) or "Mission"
  local theatre = (env and env.mission and env.mission.theatre) or ""

  local function isTrainingMission()
    if _G.DCSM_TRAINING == true then return true end
    local name = string.lower(tostring(missionName or ""))
    local patterns = CONFIG.trainingMissions or {}
    if type(patterns) == "string" then patterns = { patterns } end
    for _, pattern in ipairs(patterns) do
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
  local startedAt = nil
  local clock = wallNow()
  if clock then startedAt = clock * 1000 end
  local sessionUID = clock
    and string.format("range-%d", clock)
    or string.format("range-%d-%s", math.floor(timer.getAbsTime()), sanitize(missionName))
  local seq = 0

  local function targetFor(name)
    for _, t in ipairs(CONFIG.targets) do
      if t.name == name then return t end
    end
    return nil
  end

  local function impactCoordinate(t, radial, distance)
    if not t or not t.lat or not t.lng then return nil, nil end
    local rad = math.rad(radial or 0)
    local lat = t.lat + (distance * math.cos(rad)) / 111320
    local cosLat = math.max(0.1, math.cos(math.rad(t.lat)))
    local lng = t.lng + (distance * math.sin(rad)) / (111320 * cosLat)
    return lat, lng
  end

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

  ---------------------------------------------------------------------------
  -- Dive angle at release (MOOSE does not provide it)
  ---------------------------------------------------------------------------
  local pendingDive = {}
  local DIVE_WINDOW = 60

  local function takeDive(player, weapon)
    local key = tostring(player or "") .. "|" .. tostring(weapon or "")
    local entry = pendingDive[key]
    pendingDive[key] = nil
    if entry and (timer.getAbsTime() - entry.time) <= DIVE_WINDOW then
      return entry.dive
    end
    return nil
  end

  if world and world.addEventHandler then
    world.addEventHandler({
      onEvent = function(e)
        if not e or e.id ~= world.event.S_EVENT_SHOT then return end
        local unit, weapon = e.initiator, e.weapon
        if not unit or not weapon then return end
        local okName, player = pcall(unit.getPlayerName, unit)
        local okType, weaponName = pcall(weapon.getTypeName, weapon)
        if not okName or not okType or not player or not weaponName then return end
        local okVel, velocity = pcall(unit.getVelocity, unit)
        local dive = nil
        if okVel and velocity and velocity.y then
          local horizontal = math.sqrt(velocity.x * velocity.x + velocity.z * velocity.z)
          if horizontal > 0.1 then
            dive = math.deg(math.atan2(velocity.y, horizontal))
          end
        end
        if dive then
          pendingDive[tostring(player) .. "|" .. tostring(weaponName)] = {
            dive = dive,
            time = timer.getAbsTime(),
          }
        end
      end,
    })
  end

  ---------------------------------------------------------------------------
  -- RANGE setup
  ---------------------------------------------------------------------------
  local range = RANGE:New(CONFIG.name)
  if CONFIG.center and CONFIG.center.lat and CONFIG.center.lng then
    range:SetRangeLocation(COORDINATE:NewFromLLDD(CONFIG.center.lat, CONFIG.center.lng))
  end
  range:SetRangeRadius((CONFIG.radius or 3000) / 1000)
  range:SetScoreBombDistance(CONFIG.scoreDistanceM or 1000)
  range:TrackBombsON()
  if CONFIG.trackRockets ~= false then
    range:TrackRocketsON()
  else
    range:TrackRocketsOFF()
  end
  range:TrackMissilesOFF()

  for _, t in ipairs(CONFIG.targets or {}) do
    if t.lat and t.lng then
      range:AddBombingTargetCoordinate(
        COORDINATE:NewFromLLDD(t.lat, t.lng),
        t.name or "Target",
        t.goodHitM or CONFIG.goodHitM or 50)
    end
  end

  for _, pit in ipairs(CONFIG.strafePits or {}) do
    pcall(function()
      range:AddStrafePit(
        pit.targets, pit.boxLength, pit.boxWidth, pit.heading,
        pit.inverseHeading, pit.goodPass, pit.foulLine)
    end)
  end

  ---------------------------------------------------------------------------
  -- MOOSE handlers (exact argument order)
  ---------------------------------------------------------------------------
  function range:OnAfterImpact(From, Event, To, result, player)
    if not result then return end
    local kind = classifyWeapon(result.weapon)
    if not kind then return end
    seq = seq + 1
    local target = targetFor(result.name)
    local impactLat, impactLng = impactCoordinate(target, result.radial, result.distance)
    sendJson({
      type = "range_pass",
      session = {
        uid = sessionUID,
        name = missionName,
        theatre = theatre,
        aircraft = result.airframe,
        pilot = result.player,
        callsign = result.player,
        startedAt = startedAt,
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
        impactLat = impactLat,
        impactLng = impactLng,
        distanceM = result.distance or 0,
        bearingDeg = result.radial or 0,
        headingDeg = result.attackHdg or 0,
        diveAngleDeg = takeDive(result.player, result.weapon),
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
    sendJson({
      type = "range_pass",
      session = {
        uid = sessionUID,
        name = missionName,
        theatre = theatre,
        aircraft = result.airframe,
        pilot = result.player,
        callsign = result.player,
        startedAt = startedAt,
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

  -- Landing scores (S_EVENT_LAND).
  local landingSeq = 0
  local lastLandingAt = {}
  if world and world.addEventHandler and world.event and world.event.S_EVENT_LAND then
    world.addEventHandler({
      onEvent = function(e)
        if not e or e.id ~= world.event.S_EVENT_LAND or not e.initiator then return end
        local okPlayer, player = pcall(e.initiator.getPlayerName, e.initiator)
        if not okPlayer or not player or player == "" then return end
        local unitName = nil
        pcall(function() unitName = e.initiator:getName() end)
        local u = nil
        if UNIT and unitName then u = UNIT:FindByName(unitName) end
        local v = nil
        if u then
          v = u:GetVelocityVec3()
        else
          pcall(function() v = e.initiator:getVelocity() end)
        end
        local sink = 0
        if v and v.y then sink = -v.y end
        local roll, pitch, speed = 0, 0, 0
        local oriented = false
        if u then
          roll = u:GetRoll() or 0
          pitch = u:GetPitch() or 0
          speed = u:GetVelocityMPS() or 0
          oriented = true
        end
        if not oriented then
          -- Raw DCS orientation when the MOOSE wrapper is unavailable.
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
          if v then
            speed = math.sqrt((v.x or 0) ^ 2 + (v.y or 0) ^ 2 + (v.z or 0) ^ 2)
          end
        end
        local aircraft = ""
        pcall(function() aircraft = e.initiator:getTypeName() end)
        local airfield = e.placeDisplayName or e.place or ""
        if type(airfield) ~= "string" then airfield = tostring(airfield) end
        local now = timer.getAbsTime()
        -- Bounce detection is per aircraft, not per mission.
        local landingKey = unitName or player
        local previous = lastLandingAt[landingKey]
        local bounced = previous and ((now - previous) <= 5) or false
        lastLandingAt[landingKey] = now
        landingSeq = landingSeq + 1
        sendJson({
          type = "landing",
          session = {
            uid = sessionUID,
            name = missionName,
            theatre = theatre,
            aircraft = aircraft,
            pilot = player,
            callsign = player,
            startedAt = startedAt,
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
        }, CONFIG.landingPort)
      end,
    })
  end

  range:Start()
  say("mission script active on " .. CONFIG.host .. ":" .. tostring(CONFIG.port))
end
