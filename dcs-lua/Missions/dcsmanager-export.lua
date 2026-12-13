-- DCS Manager - native exporter (mission state)
--
-- Scores bombing, rocket and gun passes without MOOSE. The mission state cannot
-- open a socket reliably, so finished passes are serialised with net.lua2json
-- and handed to Hooks/dcsmanager-export.lua through net.dostring_in("gui", ...).
--
-- Install: add this file as a DO SCRIPT (or DO SCRIPT FILE) trigger at mission
-- start. Configure the target list in DCSM_EXPORT_CONFIG before the trigger, or
-- rely on the default: the unit or static actually hit by the weapon.
--
-- This script is a prototype: it must be validated in a real DCS mission before
-- being advertised as a scoring source. It never writes to disk or network by
-- itself.

if DCSM_EXPORT and DCSM_EXPORT.version == 1 then return end

DCSM_EXPORT = {
  version = 1,
  seq = 0,
  weapons = {},
  bursts = {},
  targets = {},
}

local E = DCSM_EXPORT
local CONFIG = _G.DCSM_EXPORT_CONFIG or {}
local MAX_WEAPONS = tonumber(CONFIG.maxWeapons) or 24
local TICK = tonumber(CONFIG.tick) or 0.1

local function log(msg)
  if env and env.info then env.info("DCSM-EXPORT: " .. tostring(msg)) end
end

local function round(value, digits)
  local factor = 10 ^ (digits or 0)
  return math.floor((tonumber(value) or 0) * factor + 0.5) / factor
end

local function deg(radians)
  return (tonumber(radians) or 0) * 180 / math.pi
end

local function wrap360(value)
  value = (tonumber(value) or 0) % 360
  if value < 0 then value = value + 360 end
  return value
end

local function distance2d(a, b)
  local dx = (a.x or 0) - (b.x or 0)
  local dz = (a.z or 0) - (b.z or 0)
  return math.sqrt(dx * dx + dz * dz)
end

local function bearing(a, b)
  local dx = (b.x or 0) - (a.x or 0)
  local dz = (b.z or 0) - (a.z or 0)
  return wrap360(math.deg(math.atan2(dz, dx)))
end

local function groundAt(point)
  if not (point and land and land.getHeight) then return 0 end
  local ok, height = pcall(land.getHeight, { x = point.x, z = point.z })
  if ok and tonumber(height) then return height end
  return 0
end

local function unitOf(object)
  if not object then return nil end
  local ok, unit = pcall(function() return object:getUnit() end)
  if ok and unit then return unit end
  local ok2, name = pcall(function() return object:getName() end)
  if ok2 and name and Unit and Unit.getByName then return Unit.getByName(name) end
  return nil
end

local function objectName(object)
  if not object then return "" end
  local ok, name = pcall(function() return object:getName() end)
  if ok and name then return name end
  return ""
end

local function targetPosition(entry)
  if entry.position then return entry.position end
  if entry.unit and Unit and Unit.getByName then
    local unit = Unit.getByName(entry.unit)
    if unit then
      local ok, point = pcall(function() return unit:getPoint() end)
      if ok then entry.position = point; return point end
    end
  end
  if entry.static and StaticObject and StaticObject.getByName then
    local object = StaticObject.getByName(entry.static)
    if object then
      local ok, point = pcall(function() return object:getPoint() end)
      if ok then entry.position = point; return point end
    end
  end
  return nil
end

local function nearestTarget(point)
  local best, bestDistance = nil, math.huge
  for _, entry in ipairs(E.targets) do
    local position = targetPosition(entry)
    if position then
      local d = distance2d(point, position)
      if d < bestDistance then
        entry.object = entry.unit and Unit and Unit.getByName and Unit.getByName(entry.unit)
          or (entry.static and StaticObject and StaticObject.getByName and StaticObject.getByName(entry.static))
        best, bestDistance = entry, d
      end
    end
  end
  if best then return best, bestDistance end
  return nil, math.huge
end

-- Health of a unit or static, 0..100. Unknown returns 0.
local function healthOf(object)
  if not object then return 0 end
  local ok, life = pcall(function() return object:getLife() end)
  if ok and tonumber(life) then
    life = tonumber(life)
    if life <= 1 then return life * 100 end
    return life
  end
  return 0
end

local function positionOf(objectOrEntry)
  if not objectOrEntry then return nil end
  if objectOrEntry.x ~= nil then return objectOrEntry end
  if objectOrEntry.position then return objectOrEntry.position end
  return targetPosition(objectOrEntry)
end

local function qualityFor(distance)
  if distance <= 15 then return "excellent" end
  if distance <= 50 then return "good" end
  if distance <= 100 then return "fair" end
  if distance <= 300 then return "poor" end
  return "miss"
end

local function send(envelope)
  if not (net and net.lua2json) then return false end
  local ok, json = pcall(net.lua2json, envelope)
  if not ok or not json then return false end
  if not (net and net.dostring_in) then return false end
  local quoted = string.format("%q", json)
  local bridged, result = pcall(net.dostring_in, "gui",
    "return DCSM_EXPORT_SEND(" .. quoted .. ")")
  return bridged and result == "ok"
end

local function playerOf(unit)
  if not unit then return "", "" end
  local name = ""
  local okPilot, pilot = pcall(function() return unit:getPlayerName() end)
  if okPilot and pilot and pilot ~= "" then name = pilot end
  return name, objectName(unit)
end

local function sessionFor(unit)
  local pilot, callsign = playerOf(unit)
  local aircraft = ""
  if unit then
    local ok, typeName = pcall(function() return unit:getTypeName() end)
    if ok then aircraft = typeName or "" end
  end
  local missionName = "DCS mission"
  if env and env.mission and env.mission.sortie then missionName = env.mission.sortie end
  local theatre = ""
  if env and env.mission and env.mission.theatre then theatre = env.mission.theatre end
  local uid = "exp-" .. tostring(missionName) .. "-" .. tostring(callsign ~= "" and callsign or pilot)
  return {
    uid = uid,
    name = missionName,
    theatre = theatre,
    aircraft = aircraft,
    pilot = pilot,
    callsign = callsign,
    training = _G.DCSM_TRAINING == true,
  }
end

local function emit(session, pass)
  E.seq = E.seq + 1
  pass.seq = E.seq
  local envelope = {
    type = "exporter",
    version = 1,
    source = "dcs-exporter",
    session = session,
    passes = { pass },
  }
  if not send(envelope) then
    log("pass " .. tostring(pass.seq) .. " could not be sent (hook missing?)")
  end
end

local function finishWeapon(id, impact, hitTarget)
  local weapon = E.weapons[id]
  if not weapon then return end
  E.weapons[id] = nil

  local target = hitTarget
  local distance = 0
  if target then
    local position = nil
    local ok, point = pcall(function() return target:getPoint() end)
    if ok then position = point end
    if position and impact then distance = distance2d(impact, position) end
  else
    local entry, d = nearestTarget(impact or weapon.release)
    if entry then
      target = entry.object
      distance = d
    end
  end

  local pass = {
    weaponKind = weapon.kind,
    weaponName = weapon.name,
    aircraft = weapon.session.aircraft,
    pilot = weapon.session.pilot,
    callsign = weapon.session.callsign,
    targetName = objectName(target),
    distanceM = round(distance, 1),
    bearingDeg = round(bearing(impact or weapon.release, positionOf(target) or (impact or weapon.release)), 1),
    headingDeg = round(weapon.heading, 1),
    diveAngleDeg = round(weapon.pitch, 1),
    rollDeg = round(weapon.roll, 1),
    altReleaseM = round(weapon.altAgl, 1),
    iasReleaseMs = round(weapon.speed, 1),
    slantRangeM = round(weapon.slant, 1),
    quality = qualityFor(distance),
    valid = true,
    missionTimeS = round(timer.getTime(), 1),
  }
  if target and weapon.targetHealthStart > 0 then
    pass.targetHealthStart = round(weapon.targetHealthStart, 1)
    pass.targetHealthEnd = round(healthOf(target), 1)
  end
  emit(weapon.session, pass)
end

local function tick()
  for id, weapon in pairs(E.weapons) do
    local object = weapon.object
    local exists = false
    if object then
      local ok, alive = pcall(function() return object:isExist() end)
      exists = ok and alive == true
    end
    if exists then
      local ok, point = pcall(function() return object:getPoint() end)
      if ok and point then
        weapon.last = point
        local ground = groundAt(point)
        if point.y <= ground + 2 then
          finishWeapon(id, point, weapon.hitTarget)
        end
      end
    else
      -- A weapon that disappears without a hit is still a miss at its last
      -- known point: losing it must not lose the pass.
      finishWeapon(id, weapon.last or weapon.release, weapon.hitTarget)
    end
  end
  return timer.getTime() + TICK
end

local function onShot(event)
  local unit = event.initiator
  if not unit then return end
  local weapon = event.weapon
  if not weapon then return end
  if next(E.weapons) and (function()
    local count = 0
    for _ in pairs(E.weapons) do count = count + 1 end
    return count >= MAX_WEAPONS
  end)() then return end

  local okPoint, point = pcall(function() return unit:getPoint() end)
  if not okPoint or not point then return end
  local okName, name = pcall(function() return weapon:getTypeName() end)
  name = okName and name or "unknown"
  local kind = "bomb"
  local lower = tostring(name):lower()
  if lower:find("rocket") or lower:find("s-") or lower:find("hydra") then kind = "rocket" end

  local okVel, velocity = pcall(function() return unit:getVelocity() end)
  local speed = 0
  if okVel and velocity then
    speed = math.sqrt((velocity.x or 0) ^ 2 + (velocity.y or 0) ^ 2 + (velocity.z or 0) ^ 2)
  end
  local okHeading, heading = pcall(function() return unit:getHeading() end)
  local okPitch, pitch = pcall(function() return unit:getPitch() end)
  local okRoll, roll = pcall(function() return unit:getBank() end)
  local session = sessionFor(unit)

  local nearest = nearestTarget(point)
  local slant = 0
  local healthStart = 0
  if nearest then
    local position = targetPosition(nearest)
    if position then
      slant = math.sqrt(distance2d(point, position) ^ 2 + (point.y - position.y) ^ 2)
      nearest.object = nearest.unit and Unit.getByName(nearest.unit) or (nearest.static and StaticObject.getByName(nearest.static))
      healthStart = healthOf(nearest.object)
    end
  end

  E.weapons[weapon] = {
    object = weapon,
    name = name,
    kind = kind,
    session = session,
    release = point,
    last = point,
    altAgl = point.y - groundAt(point),
    speed = speed,
    heading = deg(okHeading and heading or 0),
    pitch = deg(okPitch and pitch or 0),
    roll = deg(okRoll and roll or 0),
    slant = slant,
    targetHealthStart = healthStart,
  }
  log("tracking " .. name .. " (" .. kind .. ")")
end

local function onHit(event)
  local weapon = event.weapon
  local target = event.target
  if not weapon then return end
  local track = E.weapons[weapon]
  if track then
    track.hitTarget = target
  end
  -- Gun hits: attribute to the burst of the shooter.
  local unit = event.initiator
  local unitName = objectName(unitOf(unit) or unit)
  local burst = E.bursts[unitName]
  if burst then burst.hits = burst.hits + 1 end
end

local function onShootingStart(event)
  local unit = event.initiator
  if not unit then return end
  local name = objectName(unit)
  local ok, ammo = pcall(function() return unit:getAmmo() end)
  E.bursts[name] = { object = unit, start = ok and tonumber(ammo) or 0, hits = 0, session = sessionFor(unit) }
end

local function onShootingEnd(event)
  local unit = event.initiator
  if not unit then return end
  local name = objectName(unit)
  local burst = E.bursts[name]
  if not burst then return end
  E.bursts[name] = nil
  local ok, ammo = pcall(function() return unit:getAmmo() end)
  local fired = math.max(0, (burst.start or 0) - (ok and tonumber(ammo) or 0))
  if fired <= 0 then return end
  local hits = math.min(burst.hits, fired)
  local pass = {
    weaponKind = "gun",
    weaponName = "gun",
    aircraft = burst.session.aircraft,
    pilot = burst.session.pilot,
    callsign = burst.session.callsign,
    distanceM = 0,
    bearingDeg = 0,
    headingDeg = 0,
    roundsFired = fired,
    roundsHit = hits,
    hitPct = round(100 * hits / fired, 1),
    quality = hits > 0 and "good" or "miss",
    valid = true,
    missionTimeS = round(timer.getTime(), 1),
  }
  emit(burst.session, pass)
end

local handler = {}
function handler:onEvent(event)
  local ok, err = pcall(function()
    if event.id == world.event.S_EVENT_SHOT then onShot(event)
    elseif event.id == world.event.S_EVENT_HIT then onHit(event)
    elseif event.id == world.event.S_EVENT_SHOOTING_START then onShootingStart(event)
    elseif event.id == world.event.S_EVENT_SHOOTING_END then onShootingEnd(event)
    end
  end)
  if not ok then log("event error: " .. tostring(err)) end
end

world.addEventHandler(handler)

for _, entry in ipairs(CONFIG.targets or {}) do
  local position = targetPosition(entry)
  if position then
    entry.position = position
    E.targets[#E.targets + 1] = entry
  end
end

if timer and timer.scheduleFunction then
  timer.scheduleFunction(tick, nil, timer.getTime() + TICK)
end

log("active (targets=" .. tostring(#E.targets) .. ")")
