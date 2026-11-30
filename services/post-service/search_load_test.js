import http from 'k6/http';
import { check, group, sleep } from 'k6';
import { Rate, Trend } from 'k6/metrics';

// Métricas personalizadas para el motor de búsqueda (RF-50, CU-10)
const errorRate = new Rate('search_error_rate');
const postSearchLatency = new Trend('post_search_latency');
const musicSearchLatency = new Trend('music_search_latency');
const songDetailLatency = new Trend('song_detail_latency');

// Considerar 400 como respuesta esperada en las pruebas de validación negativa
http.setResponseCallback(http.expectedStatuses({ min: 200, max: 299 }, 400));

export const options = {
  stages: [
    { duration: '5s', target: 5 }, // Rampa inicial a 5 VUs
    { duration: '15s', target: 15 }, // Carga sostenida con 15 VUs concurrentes
    { duration: '5s', target: 0 }, // Rampa de bajada
  ],
  thresholds: {
    http_req_failed: ['rate<0.05'],
    http_req_duration: ['p(95)<400'],
    search_error_rate: ['rate<0.05'],
    post_search_latency: ['p(95)<350'],
    music_search_latency: ['p(95)<350'],
  },
};

const GATEWAY_URL = __ENV.GATEWAY_URL || 'http://localhost:8080';
const POST_SERVICE_URL = __ENV.POST_SERVICE_URL || 'http://localhost:8084';
const MUSIC_SERVICE_URL = __ENV.MUSIC_SERVICE_URL || 'http://localhost:8091';
const FORCE_DIRECT = (__ENV.DIRECT_MODE || 'false').toLowerCase() === 'true';

export function setup() {
  const uniqueSeed = `${Date.now()}`;
  const email = `k6_search_${uniqueSeed}@meloop.test`;
  const password = 'Password123!';
  const username = `k6search_${uniqueSeed.slice(-8)}`;

  if (!FORCE_DIRECT) {
    const regPayload = JSON.stringify({ username, email, password });
    const regRes = http.post(`${GATEWAY_URL}/auth/register`, regPayload, {
      headers: { 'Content-Type': 'application/json' },
    });

    if (regRes.status === 201 || regRes.status === 200) {
      let body = {};
      try {
        body = JSON.parse(regRes.body);
      } catch (_) {}

      let token =
        (body.data && (body.data.token || body.data.access_token)) ||
        body.token ||
        body.access_token ||
        '';

      if (!token) {
        const loginRes = http.post(
          `${GATEWAY_URL}/auth/login`,
          JSON.stringify({ email, password }),
          { headers: { 'Content-Type': 'application/json' } }
        );
        if (loginRes.status === 200) {
          try {
            const loginBody = JSON.parse(loginRes.body);
            token =
              (loginBody.data && (loginBody.data.token || loginBody.data.access_token)) ||
              loginBody.token ||
              loginBody.access_token ||
              '';
          } catch (_) {}
        }
      }

      if (token) {
        console.log('Modo Gateway autenticado activo (http://localhost:8080)');
        return {
          useGateway: true,
          token,
          userId: (body.data && body.data.id) || `k6-user-${uniqueSeed}`,
        };
      }
    }
  }

  console.log('Modo directo activo contra post-service (:8084) y music-service (:8091)');
  return {
    useGateway: false,
    token: '',
    userId: `k6-user-${uniqueSeed}`,
  };
}

function buildRequestParams(data, overrideUserId) {
  const headers = {
    'Content-Type': 'application/json',
  };
  if (data.useGateway && data.token) {
    headers['Authorization'] = `Bearer ${data.token}`;
  } else {
    headers['X-User-ID'] = overrideUserId || data.userId;
  }
  return { headers };
}

export default function (data) {
  const uniqueId = `${__VU}_${__ITER}_${Date.now()}`;
  const postBase = data.useGateway ? GATEWAY_URL : POST_SERVICE_URL;
  const musicBase = data.useGateway ? GATEWAY_URL : MUSIC_SERVICE_URL;
  const reqParams = buildRequestParams(data);

  let createdSongId = '';
  const songTitle = `Melodia K6 ${uniqueId}`;
  const artistName = `Artista Meloop ${__VU}`;

  // -------------------------------------------------------------
  // GRUPO 1: Health Checks de los servicios involucrados
  // -------------------------------------------------------------
  group('01. Health Checks (Post & Music)', function () {
    const postHealth = http.get(`${POST_SERVICE_URL}/health`);
    const musicHealth = http.get(`${MUSIC_SERVICE_URL}/health`);

    const ok = check(
      { postHealth, musicHealth },
      {
        'post-service /health 200': (r) => r.postHealth.status === 200,
        'music-service /health 200': (r) => r.musicHealth.status === 200,
      }
    );
    errorRate.add(!ok);
  });

  // -------------------------------------------------------------
  // GRUPO 2: Catálogo y Búsqueda Musical (CU-10)
  // -------------------------------------------------------------
  group('02. Busqueda de Contenido Musical (CU-10)', function () {
    const createSongPayload = JSON.stringify({
      title: songTitle,
      artist_name: artistName,
    });
    const createRes = http.post(`${musicBase}/api/v1/music`, createSongPayload, reqParams);

    const createdOk = check(createRes, {
      'crear cancion retorna 201': (r) => r.status === 201,
      'cancion devuelve id': (r) => {
        try {
          const body = JSON.parse(r.body);
          if (body && body.id) {
            createdSongId = body.id;
            return true;
          }
        } catch (_) {}
        return false;
      },
    });
    errorRate.add(!createdOk);

    const startSearch = Date.now();
    const searchRes = http.get(
      `${musicBase}/api/v1/music/search?q=${encodeURIComponent(songTitle)}&limit=10&offset=0`,
      reqParams
    );
    musicSearchLatency.add(Date.now() - startSearch);

    const searchOk = check(searchRes, {
      'busqueda musical retorna 200': (r) => r.status === 200,
      'busqueda musical encuentra la cancion': (r) => {
        try {
          const body = JSON.parse(r.body);
          return Array.isArray(body.items) && body.items.some((s) => s.title === songTitle);
        } catch (_) {
          return false;
        }
      },
    });
    errorRate.add(!searchOk);

    if (createdSongId) {
      const startDetail = Date.now();
      const detailRes = http.get(`${musicBase}/api/v1/music/${createdSongId}`, reqParams);
      songDetailLatency.add(Date.now() - startDetail);

      const detailOk = check(detailRes, {
        'detalle de cancion retorna 200': (r) => r.status === 200,
        'detalle incluye array associated_posts': (r) => {
          try {
            const body = JSON.parse(r.body);
            return body.id === createdSongId && Array.isArray(body.associated_posts);
          } catch (_) {
            return false;
          }
        },
      });
      errorRate.add(!detailOk);
    }
  });

  // -------------------------------------------------------------
  // GRUPO 3: Búsqueda de Publicaciones y Filtros (RF-50, RF-13, RF-52)
  // -------------------------------------------------------------
  group('03. Busqueda de Publicaciones y Privacidad (RF-50, RF-13, RF-52)', function () {
    const keyword = `synthwave_${uniqueId}`;

    const startPostSearch = Date.now();
    const textSearchRes = http.get(
      `${postBase}/api/v1/posts/search?q=${encodeURIComponent(keyword)}&category=all&limit=10&offset=0`,
      reqParams
    );
    postSearchLatency.add(Date.now() - startPostSearch);

    const textOk = check(textSearchRes, {
      'busqueda de posts retorna 200': (r) => r.status === 200,
      'respuesta de busqueda es un arreglo JSON': (r) => {
        try {
          return Array.isArray(JSON.parse(r.body));
        } catch (_) {
          return false;
        }
      },
    });
    errorRate.add(!textOk);

    const musicPostsRes = http.get(
      `${postBase}/api/v1/posts/search?q=a&category=music&limit=10&offset=0`,
      reqParams
    );
    const musicPostsOk = check(musicPostsRes, {
      'filtro category=music retorna 200': (r) => r.status === 200,
    });
    errorRate.add(!musicPostsOk);

    const invalidCatRes = http.get(
      `${postBase}/api/v1/posts/search?q=test&category=categoria_invalida`,
      reqParams
    );
    const invalidCatOk = check(invalidCatRes, {
      'categoria invalida retorna 400': (r) => r.status === 400,
    });
    errorRate.add(!invalidCatOk);

    const otherUserParams = buildRequestParams(data, `other_user_${__VU}`);
    const observerRes = http.get(
      `${postBase}/api/v1/posts/search?q=${encodeURIComponent(keyword)}&limit=10&offset=0`,
      otherUserParams
    );
    const observerOk = check(observerRes, {
      'busqueda desde segundo usuario retorna 200': (r) => r.status === 200,
    });
    errorRate.add(!observerOk);
  });

  sleep(0.5);
}
