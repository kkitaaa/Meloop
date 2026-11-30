import http from 'k6/http';
import { check, sleep } from 'k6';

// 200, 400 y 401 son respuestas esperadas según el caso de prueba
http.setResponseCallback(http.expectedStatuses(200, 400, 401));

export const options = {
    vus: 20,
    duration: '15s',
    summaryTrendStats: ['avg', 'min', 'med', 'max', 'p(90)', 'p(95)', 'p(99)'],
    thresholds: {
        checks: ['rate==1.0'],            // Falla la ejecución si cualquier check falla
        http_req_duration: ['p(95)<200'], // El 95% de las peticiones deben responder en < 200ms
        http_req_failed: ['rate<0.01'],   // Sin errores 5xx ni fallos de red
    },
};

function parseJSON(res) {
    try {
        return JSON.parse(res.body);
    } catch (_) {
        return null;
    }
}

function extractToken(res) {
    const body = parseJSON(res);
    return (
        body?.data?.session_token ||
        body?.data?.token ||
        body?.data?.access_token ||
        body?.session_token ||
        body?.token ||
        body?.access_token ||
        ''
    );
}

export function setup() {
    if (__ENV.AUTH_TOKEN) {
        return { token: __ENV.AUTH_TOKEN };
    }

    const authUrl = __ENV.AUTH_URL || 'http://localhost:8083';

    // 1. Si se pasan credenciales explícitas por entorno, usarlas directamente
    if (__ENV.TEST_EMAIL && __ENV.TEST_PASSWORD) {
        const loginRes = http.post(
            `${authUrl}/auth/login`,
            JSON.stringify({ email: __ENV.TEST_EMAIL, password: __ENV.TEST_PASSWORD }),
            { headers: { 'Content-Type': 'application/json' } }
        );
        const token = extractToken(loginRes);
        if (!token) {
            throw new Error(
                `No se pudo obtener token para ${__ENV.TEST_EMAIL} (status ${loginRes.status}): ${loginRes.body}`
            );
        }
        return { token };
    }

    // 2. Por defecto: registrar un usuario temporal válido según RN-08 y RN-19 y hacer login
    const ts = Date.now();
    const tempUser = `k6_feed_${ts}`;
    const tempEmail = `k6.feed.${ts}@example.test`;
    const tempPassword = 'K6FeedTest123!';

    const regRes = http.post(
        `${authUrl}/auth/register`,
        JSON.stringify({
            username: tempUser,
            email: tempEmail,
            password: tempPassword,
            fecha_nacimiento: '2000-01-01',
        }),
        { headers: { 'Content-Type': 'application/json' } }
    );

    if (regRes.status !== 201 && regRes.status !== 200) {
        throw new Error(
            `No se pudo registrar usuario temporal en ${authUrl}/auth/register (status ${regRes.status}): ${regRes.body}`
        );
    }

    const loginRes = http.post(
        `${authUrl}/auth/login`,
        JSON.stringify({ email: tempEmail, password: tempPassword }),
        { headers: { 'Content-Type': 'application/json' } }
    );

    const token = extractToken(loginRes);
    if (!token) {
        throw new Error(
            `No se pudo iniciar sesión con usuario temporal en ${authUrl}/auth/login (status ${loginRes.status}): ${loginRes.body}`
        );
    }

    return { token };
}

export default function (data) {
    const baseUrl = __ENV.BASE_URL || 'http://localhost:8084';
    const token = data.token;

    // La identidad debe provenir de la sesión validada, nunca de un header del cliente.
    const resSpoofed = http.get(`${baseUrl}/v1/feed?limit=20`, {
        headers: {
            'X-User-ID': '1',
            'Content-Type': 'application/json',
        },
    });
    check(resSpoofed, {
        'Seguridad: rechaza X-User-ID sin token Bearer con 401': (r) => r.status === 401,
    });

    const params = {
        headers: {
            'Authorization': `Bearer ${token}`,
            // Este valor debe ignorarse; el servidor deriva la identidad del token.
            'X-User-ID': 'usuario-suplantado-999',
        },
    };

    const resFeed = http.get(`${baseUrl}/v1/feed?limit=20`, params);
    const bodyFeed = parseJSON(resFeed);
    check(resFeed, {
        'Feed autenticado status 200': (r) => r.status === 200,
        'Feed devuelve un arreglo data': () => bodyFeed !== null && Array.isArray(bodyFeed.data),
        'Feed informa el límite solicitado': () => bodyFeed !== null && bodyFeed.limit === 20,
        'Feed devuelve cursor como texto o vacío': () => bodyFeed !== null &&
            (typeof bodyFeed.next_cursor === 'string' || bodyFeed.next_cursor === null),
    });

    sleep(0.3);

    const resInvalid = http.get(`${baseUrl}/v1/feed?limit=1000`, params);
    check(resInvalid, {
        'Límite inválido rechazado con 400': (r) => r.status === 400,
    });
}
