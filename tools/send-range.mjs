// tools/send-range.mjs
//
// Training-range test emitter: sends the same JSON envelope as the MOOSE RANGE
// hook, so the UDP listener, the UI and SRS can be tested without DCS.
//
// Usage:
//   node tools/send-range.mjs [--host 127.0.0.1] [--port 5005]
//                             [--kind bomb|rocket|gun] [--distance 96]
//                             [--count 1] [--interval 1000] [--training true]
//
// Examples:
//   node tools/send-range.mjs --kind bomb --distance 96
//   node tools/send-range.mjs --kind rocket --count 6 --interval 300
//   node tools/send-range.mjs --kind gun --distance 0

import dgram from 'node:dgram';

function arg(name, fallback) {
  const index = process.argv.indexOf(`--${name}`);
  return index >= 0 && process.argv[index + 1] !== undefined ? process.argv[index + 1] : fallback;
}

const host = arg('host', '127.0.0.1');
const port = Number(arg('port', 5005));
const kind = String(arg('kind', 'bomb')).toLowerCase();
const distance = Number(arg('distance', 96.4));
const count = Math.max(1, Number(arg('count', 1)));
const interval = Math.max(0, Number(arg('interval', 1000)));
const training = arg('training', 'false') === 'true';

if (!Number.isInteger(port) || port <= 0 || port > 65535) {
  console.error(`invalid port: ${arg('port', 5005)} (expected 1..65535)`);
  process.exit(2);
}
if (!['bomb', 'rocket', 'gun'].includes(kind)) {
  console.error(`invalid kind: ${kind} (expected bomb, rocket or gun)`);
  process.exit(2);
}
if (!Number.isFinite(distance) || distance < 0 || distance > 20000) {
  console.error(`invalid distance: ${arg('distance', 96.4)} (expected 0..20000)`);
  process.exit(2);
}

const socket = dgram.createSocket('udp4');
socket.on('error', (error) => {
  console.error(`udp error: ${error.message}`);
  process.exit(1);
});

const sessionUID = `range-test-${Math.floor(Date.now() / 1000)}`;
const startedAt = Date.now();
let seq = 0;

function payload() {
  seq += 1;
  const pass = {
    seq,
    weaponKind: kind,
    weaponName: kind === 'gun' ? 'canon' : kind === 'rocket' ? 'S-8' : 'Mk 118',
    aircraft: 'FA-18C_hornet',
    pilot: 'Test Pilot',
    callsign: 'Colt 1-1',
    rangeName: 'Test Range',
    targetName: 'Target 1',
    targetLat: 42.301,
    targetLng: 41.701,
    distanceM: kind === 'gun' ? 0 : distance,
    bearingDeg: 90,
    headingDeg: 0,
    quality: kind === 'gun' ? undefined : distance <= 50 ? 'good' : 'fair',
    missionTimeS: (Date.now() - startedAt) / 1000,
    realTs: Date.now(),
  };
  if (kind === 'gun') {
    pass.roundsFired = 40;
    pass.roundsHit = 22;
    pass.hitPct = 55;
  }
  return {
    type: 'range_pass',
    session: {
      uid: sessionUID,
      name: 'Test Range',
      theatre: 'Caucasus',
      aircraft: 'FA-18C_hornet',
      pilot: 'Test Pilot',
      startedAt,
      training,
    },
    pass,
  };
}

let sent = 0;
function send() {
  const body = Buffer.from(JSON.stringify(payload()));
  socket.send(body, port, host, (error) => {
    if (error) {
      console.error(`send failed: ${error.message}`);
      socket.close();
      process.exit(1);
    }
    sent += 1;
    console.log(`sent #${sent} ${kind} ${distance} m to ${host}:${port}`);
    if (sent >= count) {
      socket.close();
      return;
    }
    setTimeout(send, interval);
  });
}

console.log(`session ${sessionUID}`);
send();
