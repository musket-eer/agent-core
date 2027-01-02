"""Check discovery without credentials. Optional MCP_CHATGPT_TOKEN tests account linking."""
import argparse
import base64
import uuid
import json
import os
from urllib.request import build_opener, HTTPRedirectHandler, Request
from urllib.error import HTTPError, URLError

RESOURCE = 'https://api.mostlearned.xyz/mcp/oauth'
ISSUER = 'https://ugdcxitnwufjrzqfyanm.supabase.co/auth/v1'
PATH = '/.well-known/oauth-protected-resource/mcp/oauth'


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


def require(value, message):
    if not value:
        raise SystemExit(message)


def check_human(post, course):
    """Read-only smoke check. Never log IDs, course data or raw errors."""
    def call(name, arguments, number):
        result = post('tools/call', dict(name=name, arguments=arguments), number)
        require(not result.get('isError'), name + ' failed')
        content = result['content']
        require(content and content[0]['type'] == 'text', name + ' missing text response')
        return json.loads(content[0]['text']), content

    lesson = None
    for number, name in enumerate(('list_courses', 'list_course_lessons', 'get_learning_progress',
                                   'list_tasks', 'list_assignments', 'list_evaluations'), 10):
        data, _ = call(name, {} if name == 'list_courses' else {'course_id': course}, number)
        rows = data.get('items')
        require(isinstance(rows, list), name + ' missing items')
        if name == 'list_course_lessons':
            require(rows, 'Choose a course with at least one lesson')
            lesson = rows[0]['id']
        if name == 'get_learning_progress':
            require(len(rows) == 1 and rows[0]['id'] == course, 'Unexpected progress scope')
        print(name, 'passed')
    data, content = call('generate_lesson', {
        'lesson_id': lesson, 'explanation': 'Visual rendering check', 'example': 'Square x',
        'visual': {'kind': 'function_plot', 'title': 'Square',
                   'params': dict(a=1, b=0, c=0, xMin=-4, xMax=4)}
    }, 16)
    require('curriculum' in data and any(
        part['type'] == 'image' and part.get('mimeType') == 'image/png'
        and base64.b64decode(part['data'], validate=True).startswith(bytes.fromhex('89504e470d0a1a0a'))
        for part in content), 'Lesson missing curriculum or PNG')
    print('generate_lesson passed')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--local', action='store_true', help='Check the listener on 127.0.0.1:8090')
    parser.add_argument('--read', action='store_true', help='Verify authorized list_courses without printing private data')
    parser.add_argument('--human-course', type=uuid.UUID, help='Check all seven reads on an owned course with lessons')
    args = parser.parse_args()
    client = build_opener(NoRedirect())
    origin = 'http://127.0.0.1:8090' if args.local else RESOURCE.removesuffix('/mcp/oauth')
    headers = {'Accept': 'application/json, text/event-stream', 'Content-Type': 'application/json'}

    def post(method, params, number=1):
        body = dict(jsonrpc='2.0', method=method, params=params)
        if number:
            body['id'] = number
        with client.open(Request(origin+'/mcp/oauth', json.dumps(body).encode(), headers), timeout=15) as response:
            if not number:
                require(response.status == 202, 'Notification rejected')
                return
            data = json.load(response)
            require(data.get('id') == number and 'result' in data, 'RPC failed for '+method)
            return data['result']

    try:
        post('tools/list', {})
    except HTTPError as exc:
        challenge = exc.headers.get('WWW-Authenticate', '')
        require(exc.code == 401 and 'resource_metadata="' + RESOURCE.removesuffix('/mcp/oauth') + PATH + '"' in challenge,
                f'Expected OAuth challenge, received HTTP {exc.code}. Check the MCP service and nginx routes.')
    else:
        raise SystemExit('Unexpected anonymous access')

    with client.open(origin+PATH, timeout=15) as response:
        meta = json.load(response)
    require(meta.get('resource') == RESOURCE and meta.get('authorization_servers') == [ISSUER]
            and 'openid' in meta.get('scopes_supported', []), 'Incorrect protected resource metadata')
    with client.open(ISSUER+'/.well-known/openid-configuration', timeout=15) as response:
        config = json.load(response)
    require(config.get('issuer') == ISSUER and 'S256' in config.get('code_challenge_methods_supported', [])
            and config.get('authorization_endpoint') == ISSUER+'/oauth/authorize'
            and config.get('token_endpoint') == ISSUER+'/oauth/token', 'Incorrect OAuth discovery')
    print('OAuth challenge, resource metadata and issuer discovery passed.')
    token = os.environ.get('MCP_CHATGPT_TOKEN')
    require(not (args.read or args.human_course) or token, 'Set MCP_CHATGPT_TOKEN locally for the read check.')
    if not token:
        print('Authenticated handshake skipped. No MCP_CHATGPT_TOKEN provided.')
        return
    headers['Authorization'] = 'Bearer '+token
    result = post('initialize', dict(protocolVersion='2025-11-25', capabilities={},
                                     clientInfo=dict(name='mostlearned-check', version='1')))
    headers['MCP-Protocol-Version'] = result['protocolVersion']
    post('notifications/initialized', {}, None)
    tools = post('tools/list', {}, 2)['tools']
    names = {tool['name'] for tool in tools}
    require('connection_status' in names, 'Connection tool missing')
    print('Available tools:', ', '.join(sorted(names)))
    if args.read:
        require('list_courses' in names, 'Learning tools disabled')
        courses = post('tools/call', dict(name='list_courses', arguments={}), 4)
        require(not courses.get('isError') and isinstance(json.loads(courses['content'][0]['text']).get('items'), list),
                'Read check failed. Check permissions and database setup.')
    status = post('tools/call', dict(name='connection_status', arguments={}), 3)
    require(not status.get('isError') and json.loads(status['content'][0]['text']).get('connected') is True,
            'Account linking failed')
    print('Authenticated handshake and connection_status passed.')
    if args.human_course:
        check_human(post, str(args.human_course))


if __name__ == '__main__':
    try:
        main()
    except (URLError, ValueError, KeyError, TimeoutError) as exc:
        raise SystemExit('MCP check failed: '+str(exc)) from None
