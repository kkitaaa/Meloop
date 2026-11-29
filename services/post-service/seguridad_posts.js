import http from 'k6/http';
import { check } from 'k6';

const BASE_SERVICE_URL = (__ENV.POST_SERVICE_URL || 'http://localhost:8084').replace(/\/+$/, '');
const BASE_URL = `${BASE_SERVICE_URL}/api/v1/posts`;
const AUTHOR_USER_ID = __ENV.AUTHOR_USER_ID || '';
const AUTHOR_TOKEN = __ENV.AUTHOR_TOKEN || '';
const INTRUDER_USER_ID = __ENV.INTRUDER_USER_ID || '';
const INTRUDER_TOKEN = __ENV.INTRUDER_TOKEN || '';
// auth-service currently issues 32-character hex IDs; accept those and UUIDs
// used by existing environments.
const USER_ID_PATTERN = /^(?:[0-9a-f]{32}|[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12})$/i;

for (const [name, value] of Object.entries({
    AUTHOR_USER_ID,
    AUTHOR_TOKEN,
    INTRUDER_USER_ID,
    INTRUDER_TOKEN,
})) {
    if (!value) {
        throw new Error(`Missing required environment variable: ${name}`);
    }
}
if (!USER_ID_PATTERN.test(AUTHOR_USER_ID) || !USER_ID_PATTERN.test(INTRUDER_USER_ID)) {
    throw new Error('AUTHOR_USER_ID and INTRUDER_USER_ID must be valid user IDs');
}
if (AUTHOR_USER_ID === INTRUDER_USER_ID) {
    throw new Error('AUTHOR_USER_ID and INTRUDER_USER_ID must identify different users');
}

http.setResponseCallback(http.expectedStatuses(200, 201, 401, 403, 404));

export const options = {
    vus: 1,
    iterations: 1,
    thresholds: {
        checks: ['rate==1.0'],
    },
};

const headersFor = (token, spoofedUserID) => {
    const headers = {
        Authorization: `Bearer ${token}`,
        'Content-Type': 'application/json',
    };
    if (spoofedUserID) {
        headers['X-User-ID'] = spoofedUserID;
    }
    return headers;
};

export default function () {
    const originalContent = `k6 seguridad ${Date.now()}`;
    const authorHeaders = headersFor(AUTHOR_TOKEN);
    const intruderHeaders = headersFor(INTRUDER_TOKEN, AUTHOR_USER_ID);
    const spoofedAnonymousHeaders = { 'X-User-ID': AUTHOR_USER_ID };
    const createResponse = http.post(
        BASE_URL,
        JSON.stringify({ content: originalContent }),
        { headers: authorHeaders }
    );

    check(createResponse, {
        'author creates a post with HTTP 201': (response) => response.status === 201,
    });
    if (createResponse.status !== 201) {
        throw new Error(`Post creation failed with HTTP ${createResponse.status}`);
    }

    const createdPost = createResponse.json();
    const postID = createdPost && createdPost.id;
    check(createResponse, {
        'created post belongs to the authenticated author': () =>
            Boolean(postID) && createdPost.author_id === AUTHOR_USER_ID,
    });
    if (!postID || createdPost.author_id !== AUTHOR_USER_ID) {
        throw new Error('The created post ID or authenticated author does not match');
    }

    const unauthenticatedEdit = http.put(
        `${BASE_URL}/${postID}`,
        JSON.stringify({ content: 'unauthenticated edit' }),
        { headers: spoofedAnonymousHeaders }
    );
    const unauthenticatedDelete = http.del(
        `${BASE_URL}/${postID}`,
        null,
        { headers: spoofedAnonymousHeaders }
    );
    check(unauthenticatedEdit, {
        'unauthenticated edit is rejected with HTTP 401': (response) => response.status === 401,
    });
    check(unauthenticatedDelete, {
        'unauthenticated delete is rejected with HTTP 401': (response) => response.status === 401,
    });

    const forbiddenEdit = http.put(
        `${BASE_URL}/${postID}`,
        JSON.stringify({ content: 'forged edit' }),
        { headers: intruderHeaders }
    );
    check(forbiddenEdit, {
        'different authenticated user cannot edit (HTTP 403 despite forged X-User-ID)': (response) =>
            response.status === 403,
    });
    const postAfterForbiddenEdit = http.get(`${BASE_URL}/${postID}`, { headers: authorHeaders });
    check(postAfterForbiddenEdit, {
        'rejected edit leaves the original post and content unchanged': (response) =>
            response.status === 200 && response.json('content') === originalContent,
    });

    const forbiddenDelete = http.del(`${BASE_URL}/${postID}`, null, { headers: intruderHeaders });
    check(forbiddenDelete, {
        'different authenticated user cannot delete (HTTP 403 despite forged X-User-ID)': (response) =>
            response.status === 403,
    });
    const postAfterForbiddenDelete = http.get(`${BASE_URL}/${postID}`, { headers: authorHeaders });
    check(postAfterForbiddenDelete, {
        'rejected delete leaves the original post and content unchanged': (response) =>
            response.status === 200 && response.json('content') === originalContent,
    });

    const missingPostID = '00000000-0000-0000-0000-000000000000';
    const missingEdit = http.put(
        `${BASE_URL}/${missingPostID}`,
        JSON.stringify({ content: 'missing edit' }),
        { headers: authorHeaders }
    );
    const missingDelete = http.del(`${BASE_URL}/${missingPostID}`, null, { headers: authorHeaders });
    check(missingEdit, {
        'editing a missing post returns HTTP 404': (response) => response.status === 404,
    });
    check(missingDelete, {
        'deleting a missing post returns HTTP 404': (response) => response.status === 404,
    });

    const updatedContent = `${originalContent} (edited by author)`;
    const authorizedEdit = http.put(
        `${BASE_URL}/${postID}`,
        JSON.stringify({ content: updatedContent }),
        { headers: authorHeaders }
    );
    check(authorizedEdit, {
        'author can edit their own post with HTTP 200': (response) => response.status === 200,
    });
    const postAfterAuthorizedEdit = http.get(`${BASE_URL}/${postID}`, { headers: authorHeaders });
    check(postAfterAuthorizedEdit, {
        'authorized edit persists the new content': (response) =>
            response.status === 200 && response.json('content') === updatedContent,
    });

    const authorizedDelete = http.del(`${BASE_URL}/${postID}`, null, { headers: authorHeaders });
    check(authorizedDelete, {
        'author can delete their own post with HTTP 200': (response) => response.status === 200,
    });
    const postAfterAuthorizedDelete = http.get(`${BASE_URL}/${postID}`, { headers: authorHeaders });
    check(postAfterAuthorizedDelete, {
        'authorized delete removes the post with HTTP 404': (response) => response.status === 404,
    });
}
