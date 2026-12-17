-- Replace this placeholder with the Supabase OAuth application ID registered
-- for ChatGPT. Install this function as a Custom Access Token Hook only if no
-- hook already exists. If one exists, merge the client-specific claim changes
-- into that hook so its existing authorization rules still run.

begin;

create function public.mostlearned_mcp_oauth_token_hook(event jsonb)
returns jsonb
language plpgsql
stable
security invoker
set search_path = ''
as $hook$
declare
  claims jsonb := event -> 'claims';
  chatgpt_client_id constant text := 'REPLACE_WITH_REGISTERED_CLIENT_ID';
begin
  if chatgpt_client_id <> 'REPLACE_WITH_REGISTERED_' || 'CLIENT_ID'
    and claims ->> 'client_id' = chatgpt_client_id then
    claims := claims || jsonb_build_object(
      'aud', 'https://api.mostlearned.xyz/mcp/oauth',
      'mcp_scope', 'mcp:connect'
    );
  end if;

  return jsonb_build_object('claims', claims);
end;
$hook$;

revoke execute on function public.mostlearned_mcp_oauth_token_hook(jsonb)
  from public, anon, authenticated;
grant execute on function public.mostlearned_mcp_oauth_token_hook(jsonb)
  to supabase_auth_admin;

commit;
