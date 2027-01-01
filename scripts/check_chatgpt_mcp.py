"""Check discovery without credentials. Optional MCP_CHATGPT_TOKEN tests account linking."""
import argparse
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


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--local', action='store_true', help='Check the listener on 127.0.0.1:8090')
    parser.add_argument('--read', action='store_true', help='Verify authorized list_courses without printing private data')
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
    require(not args.read or token, 'Set MCP_CHATGPT_TOKEN locally for the read check.')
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


if __name__ == '__main__':
    try:
        main()
    except (URLError, ValueError, KeyError, TimeoutError) as exc:
        raise SystemExit('MCP check failed: '+str(exc)) from None
