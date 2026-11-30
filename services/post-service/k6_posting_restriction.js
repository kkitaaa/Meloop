import http from 'k6/http';
import { check, sleep } from 'k6';

const BASE_URL = __ENV.POST_SERVICE_URL || 'http://localhost:8084';
const RESTRICTED_USER = __ENV.RESTRICTED_USER_ID || 'k6-rn13-restricted';
const ALLOWED_USER = __ENV.ALLOWED_USER_ID || 'k6-rn13-allowed';

export const options = {
  scenarios: {
    rn13_functional_check: {
      executor: 'per-vu-iterations',
      vus: 1,
      iterations: 1,
      exec: 'verifyRestrictionBehavior',
    },
    rn13_load_check: {
      executor: 'ramping-vus',
      startTime: '1s',
      startVUs: 2,
      stages: [
        { duration: '5s', target: 10 },
        { duration: '10s', target: 20 },
        { duration: '5s', target: 0 },
      ],
      exec: 'loadRestrictionEndpoints',
    },
  },
  thresholds: {
    http_req_duration: ['p(95)<300', 'p(99)<500'],
    checks: ['rate==1.0'],
  },
};

export function verifyRestrictionBehavior() {
  const restrictedHeaders = {
    'Content-Type': 'application/json',
    'X-User-ID': RESTRICTED_USER,
  };

  // 1. Crear publicación -> 403 POSTING_RESTRICTED con until
  const postRes = http.post(
    `${BASE_URL}/api/v1/posts`,
    JSON.stringify({ content: 'Intento de publicación restringida' }),
    { headers: restrictedHeaders }
  );
  check(postRes, {
    'crear post restringido -> 403': (r) => r.status === 403,
    'crear post error es POSTING_RESTRICTED': (r) => r.json('error') === 'POSTING_RESTRICTED',
    'crear post incluye fecha until': (r) => Boolean(r.json('until')),
  });

  // 2. Comentar -> 403 POSTING_RESTRICTED
  const commentRes = http.post(
    `${BASE_URL}/api/v1/posts/post-demo-1/comments`,
    JSON.stringify({ author_id: RESTRICTED_USER, content: 'Intento de comentario' }),
    { headers: restrictedHeaders }
  );
  check(commentRes, {
    'comentar restringido -> 403': (r) => r.status === 403,
    'comentar error es POSTING_RESTRICTED': (r) => r.json('error') === 'POSTING_RESTRICTED',
  });

  // 3. Responder comentario -> 403 POSTING_RESTRICTED
  const replyRes = http.post(
    `${BASE_URL}/api/v1/posts/post-demo-1/comments/comment-demo-1/replies`,
    JSON.stringify({ author_id: RESTRICTED_USER, content: 'Intento de respuesta' }),
    { headers: restrictedHeaders }
  );
  check(replyRes, {
    'responder restringido -> 403': (r) => r.status === 403,
    'responder error es POSTING_RESTRICTED': (r) => r.json('error') === 'POSTING_RESTRICTED',
  });

  // 4. Compartir -> 403 POSTING_RESTRICTED
  const shareRes = http.post(
    `${BASE_URL}/api/v1/posts/post-demo-1/share`,
    JSON.stringify({ platform: 'internal' }),
    { headers: restrictedHeaders }
  );
  check(shareRes, {
    'compartir restringido -> 403': (r) => r.status === 403,
    'compartir error es POSTING_RESTRICTED': (r) => r.json('error') === 'POSTING_RESTRICTED',
  });

  // 5. Lectura sigue permitida -> 200 OK
  const readFeedRes = http.get(`${BASE_URL}/v1/feed?page=1&limit=5`, {
    headers: { 'X-User-ID': RESTRICTED_USER },
  });
  check(readFeedRes, {
    'leer feed con restricción -> 200': (r) => r.status === 200,
  });

  const readSavedRes = http.get(`${BASE_URL}/api/v1/users/me/saved`, {
    headers: { 'X-User-ID': RESTRICTED_USER },
  });
  check(readSavedRes, {
    'leer guardados con restricción -> 200': (r) => r.status === 200,
  });
}

export function loadRestrictionEndpoints() {
  const isRestricted = __VU % 2 === 0;
  const userId = isRestricted ? RESTRICTED_USER : ALLOWED_USER;

  const res = http.post(
    `${BASE_URL}/api/v1/posts/post-demo-1/share`,
    JSON.stringify({ platform: 'internal' }),
    {
      headers: {
        'Content-Type': 'application/json',
        'X-User-ID': userId,
      },
    }
  );

  check(res, {
    'carga devuelve estado esperado (403 restringido / 200 permitido)': (r) =>
      isRestricted ? r.status === 403 : r.status === 200,
  });

  sleep(0.1);
}