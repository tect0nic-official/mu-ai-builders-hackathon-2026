import http from 'k6/http';
import { check } from 'k6';
import { Trend, Counter } from 'k6/metrics';
const B = __ENV.B || 'http://160.25.5.64:8080';
const H = { 'X-Actor': 'k6', 'X-Role': 'operator', 'Content-Type': 'application/json' };
const t = {}; ['run','replay','incident','slo','observations','readyz','incidents_list'].forEach(n => t[n] = new Trend('lat_' + n, true));
const errs = new Counter('errors_non2xx');
export const options = {
  scenarios: { mix: { executor: 'shared-iterations', vus: 8, iterations: 10000, maxDuration: '20m' } },
  thresholds: { http_req_failed: ['rate<0.01'], 'http_req_duration': ['p(99)<1000'] },
  summaryTrendStats: ['avg','min','med','p(90)','p(95)','p(99)','max'],
};
const SC = 'ABCDEFGHIJKLMNOPQ'.split('');
let lastId = null, lastKey = null, lastSc = 'A';
function rec(name, r, ok) { t[name].add(r.timings.duration); if (!ok) errs.add(1, { ep: name, code: String(r.status) }); }
export default function () {
  const x = Math.random();
  if (x < 0.30) {
    lastSc = SC[Math.floor(Math.random() * SC.length)]; lastKey = `k6-${__VU}-${__ITER}-${Date.now()}`;
    const r = http.post(`${B}/scenarios/${lastSc}/run`, null, { headers: Object.assign({ 'Idempotency-Key': lastKey }, H), tags: { ep: 'run' } });
    const ok = r.status === 201 || r.status === 200; rec('run', r, ok); check(r, { 'run 2xx': () => ok });
    if (ok) { try { lastId = r.json('id'); } catch (e) {} }
  } else if (x < 0.40 && lastKey) {
    const r = http.post(`${B}/scenarios/${lastSc}/run`, null, { headers: Object.assign({ 'Idempotency-Key': lastKey }, H), tags: { ep: 'replay' } });
    const ok = r.status === 200 || r.status === 201; rec('replay', r, ok); check(r, { 'replay 2xx': () => ok });
  } else if (x < 0.65 && lastId) {
    const r = http.get(`${B}/incidents/${lastId}`, { tags: { ep: 'incident' } }); rec('incident', r, r.status === 200);
  } else if (x < 0.78) {
    const r = http.get(`${B}/slo`, { tags: { ep: 'slo' } }); rec('slo', r, r.status === 200);
  } else if (x < 0.90) {
    const r = http.get(`${B}/observations?scenario=${SC[Math.floor(Math.random()*8)]}`, { tags: { ep: 'observations' } }); rec('observations', r, r.status === 200);
  } else if (x < 0.99) {
    const r = http.get(`${B}/readyz`, { tags: { ep: 'readyz' } }); rec('readyz', r, r.status === 200);
  } else {
    const r = http.get(`${B}/incidents`, { tags: { ep: 'incidents_list' } }); rec('incidents_list', r, r.status === 200);
  }
}
