// tools/send-landing.mjs
//
// Landing test emitter: sends the same JSON envelope as S_EVENT_LAND, so the
// UDP listener, the Landings panel and SRS can be tested without DCS.
//
// Usage:
//   node tools/send-landing.mjs [--host 127.0.0.1] [--port 5006]
//                               [--sink 1.2] [--roll 2] [--pitch 8]
//                               [--speed 65] [--airfield Kutaisi]
//                               [--count 1] [--interval 1000] [--training true]
//
// Examples:
//   node tools/send-landing.mjs --sink 1.2 --roll 2
//   node tools/send-landing.mjs --sink 5.5 --roll 9 --airfield Batumi

import dgram from 'node:dgram';

function arg(name, fallback) {
  const index = process.argv.indexOf(`--${name}`);
  return index >= 0 && process.argv[index + 1] !== undefined ? process.argv[index + 1] : fallback;
}

function number(name, fallback) {
  const raw = arg(name, String(fallback));
  const value = Number(raw);
  if (!Number.isFinite(value)) {
    console.error(`invalid ${name}: ${raw}`);
    process.exit(2);
  }
  return value;
}

const host = arg('host', '127.0.0.1');
const port = Number(arg('port', 5006));
const sink = number('sink', 1.2);
const roll = number('roll', 2);
const pitch = number('pitch', 8);
const speed = number('speed', 65);
const airfield = arg('airfield', 'Kutaisi');
const count = Math.max(1, Number(arg('count', 1)));
const interval = Math.max(0, Number(arg('interval', 1000)));
const training = arg('training', 'false') === 'true';

if (!Number.isInteger(port) || port <= 0 || port > 65535) {
  console.error(`invalid port: ${arg('port', 5006)} (expected 1..65535)`);
  process.exit(2);
}
if (sink < 0 || sink > 50) {
  console.error('sink must be between 0 and 50 m/s');
  process.exit(2);
}
if (Math.abs(roll) > 90 || Math.abs(pitch) > 90) {
  console.error('roll and pitch must be between -90 and 90 degrees');
  process.exit(2);
}

const socket = dgram.createSocket('udp4');
socket.on('error', (error) => {
  console.error(`udp error: ${error.message}`);
  process.exit(1);
});

// Milliseconds and pid keep two quick invocations from sharing a session and
// therefore a landing UID, which the backend would correctly treat as a retry.
const sessionUID = `landing-test-${Date.now()}-${process.pid}`;
let seq = 0;

function payload() {
  seq += 1;
  return {
    type: 'landing',
    session: {
      uid: sessionUID,
      name: 'Landing Test',
      theatre: 'Caucasus',
      aircraft: 'FA-18C_hornet',
      pilot: 'Test Pilot',
      callsign: 'Colt 1-1',
      startedAt: Date.now(),
      training,
    },
    landing: {
      uid: `${sessionUID}-${seq}`,
      aircraft: 'FA-18C_hornet',
      pilot: 'Test Pilot',
      callsign: 'Colt 1-1',
      airfield,
      sinkMps: sink,
      rollDeg: roll,
      pitchDeg: pitch,
      speedMps: speed,
      bounced: false,
      realTs: Date.now(),
    },
  };
}

function send() {
  const body = Buffer.from(JSON.stringify(payload()));
  socket.send(body, port, host, (error) => {
    if (error) {
      console.error(`send failed: ${error.message}`);
      socket.close();
      process.exit(1);
    }
    console.log(`landing ${seq}/${count} -> ${host}:${port} sink=${sink} roll=${roll} ${airfield}`);
  });
}

for (let i = 0; i < count; i += 1) {
  setTimeout(send, i * interval);
}

setTimeout(() => socket.close(), Math.max(0, (count - 1) * interval) + 200);
