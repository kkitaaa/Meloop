import http from 'k6/http';
import { check, sleep } from 'k6';

const BASE_URL = __ENV.POST_SERVICE_URL || 'http://localhost:8084';
const TOKEN = __ENV.POST_SERVICE_TOKEN || '';
const EXPECTED_ROCK_POST_ID = __ENV.EXPECTED_ROCK_POST_ID || '';
const EXPECTED_RECENT_POST_ID = __ENV.EXPECTED_RECENT_POST_ID || '';

export const options = {
  scenarios: {
    // 1. Prueba controlada de ranking personalizado vs cronológico (RF-26)
    controlled_ranking_check: {
      executor: 'per-vu-iterations',
      vus: 1,
      iterations: 1,
      exec: 'verifyControlledRanking',
    },
    // 2. Prueba de carga y umbral de latencia sobre el feed (caché hit + miss)
    feed_load_threshold: {
      executor: 'ramping-vus',
      startTime: '1s',
      startVUs: 2,
      stages: [
        { duration: '5s', target: 10 },
        { duration: '10s', target: 20 },
        { duration: '5s', target: 0 },
      ],
      exec: 'loadFeedEndpoints',
    },
  },
  thresholds: {
    http_req_failed: ['rate<0.01'],
    http_req_duration: ['p(95)<300', 'p(99)<500'],
    checks: ['rate==1.0'],
  },
};

export function verifyControlledRanking() {
  // A. Usuario con preferencia "rock" -> modo personalizado por defecto
  const resPersonalized = http.get(`${BASE_URL}/v1/feed?mode=personalized&limit=10`, {
    headers: { Authorization: `Bearer ${TOKEN}` },
  });

  check(resPersonalized, {
    'RF-26 personalized status 200': (r) => r.status === 200,
    'RF-26 modo por defecto es personalized': (r) => r.json('mode') === 'personalized',
    'RF-26 usuario rock ve primero post de rock': (r) => {
      const data = r.json('data') || [];
      return EXPECTED_ROCK_POST_ID !== '' && data.length >= 2 && data[0].id === EXPECTED_ROCK_POST_ID;
    },
  });

  // B. Mismo usuario con ?mode=recent -> orden puramente cronológico (postPop es más reciente)
  const resRecent = http.get(`${BASE_URL}/v1/feed?mode=recent&limit=10`, {
    headers: { Authorization: `Bearer ${TOKEN}` },
  });

  check(resRecent, {
    'RF-26 recent status 200': (r) => r.status === 200,
    'RF-26 modo es recent': (r) => r.json('mode') === 'recent',
    'RF-26 modo recent ordena cronológicamente': (r) => {
      const data = r.json('data') || [];
      return EXPECTED_RECENT_POST_ID !== '' && data.length >= 2 && data[0].id === EXPECTED_RECENT_POST_ID;
    },
  });
}

export function loadFeedEndpoints() {
  const isRecent = __ITER % 4 === 0;

  const url = isRecent
    ? `${BASE_URL}/v1/feed?mode=recent&limit=10`
    : `${BASE_URL}/v1/feed?mode=personalized&limit=10`;

  const res = http.get(url, {
    headers: { Authorization: `Bearer ${TOKEN}` },
  });

  check(res, {
    'carga feed responde 200': (r) => r.status === 200,
    'carga feed retorna lista': (r) => Array.isArray(r.json('data')),
  });

  sleep(0.1);
}
