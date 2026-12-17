BEGIN;

INSERT INTO companies(name,nkey) VALUES ('Northstar Commerce','northstar-commerce')
ON CONFLICT (nkey) DO UPDATE SET name=EXCLUDED.name;

WITH c AS (SELECT id FROM companies WHERE nkey='northstar-commerce')
INSERT INTO company_scope(company_id,kind,domain,raw,reason)
SELECT id,'domain','northstar-commerce.example','northstar-commerce.example','Authorized external assessment' FROM c
ON CONFLICT (company_id,domain) DO NOTHING;

WITH c AS (SELECT id FROM companies WHERE nkey='northstar-commerce')
INSERT INTO assets(type,company_id,domain,root_domain,record_type,record_value,technologies,status_code,page_title,url,service_type,service_name,port,method,extra)
SELECT 'root_domain',id,'northstar-commerce.example','northstar-commerce.example',NULL,NULL,'{}',NULL,NULL,NULL,NULL,NULL,NULL,NULL,'{}'::jsonb FROM c
ON CONFLICT DO NOTHING;
WITH c AS (SELECT id FROM companies WHERE nkey='northstar-commerce')
INSERT INTO assets(type,company_id,domain,root_domain,record_type,record_value,technologies,status_code,page_title,url,service_type,service_name,port,method,extra)
SELECT 'subdomain',id,'portal.northstar-commerce.example','northstar-commerce.example','A',ARRAY['203.0.113.24'],ARRAY['Cloudflare','Next.js'],200,'Northstar Customer Portal',NULL,NULL,NULL,NULL,NULL,'{"environment":"production"}'::jsonb FROM c
ON CONFLICT DO NOTHING;
WITH c AS (SELECT id FROM companies WHERE nkey='northstar-commerce')
INSERT INTO assets(type,company_id,domain,root_domain,url,service_type,service_name,port,status_code,page_title,technologies,extra)
SELECT 'service',id,'api.northstar-commerce.example','northstar-commerce.example','https://api.northstar-commerce.example','http','HTTPS',443,200,'Northstar API',ARRAY['nginx','Go','PostgreSQL'],'{"tls":"TLS 1.3"}'::jsonb FROM c
ON CONFLICT DO NOTHING;
WITH c AS (SELECT id FROM companies WHERE nkey='northstar-commerce')
INSERT INTO assets(type,company_id,domain,root_domain,url,method,technologies,extra)
SELECT 'endpoint',id,'api.northstar-commerce.example','northstar-commerce.example','https://api.northstar-commerce.example/v1/orders/{id}','GET',ARRAY['REST'],'{"auth":"bearer"}'::jsonb FROM c
ON CONFLICT DO NOTHING;

INSERT INTO explorations(description,goal,status,round_no,created_at,updated_at)
SELECT 'External assessment of the customer portal and public API','Identify exploitable authorization and injection weaknesses','achieved',12,now()-interval '3 days',now()-interval '2 days'
WHERE NOT EXISTS (SELECT 1 FROM explorations WHERE description='External assessment of the customer portal and public API');

WITH e AS (SELECT id,description,goal FROM explorations WHERE description='External assessment of the customer portal and public API'),
     c AS (SELECT id FROM companies WHERE nkey='northstar-commerce'),
     p AS (SELECT id FROM llm_profiles WHERE is_default LIMIT 1)
INSERT INTO tasks(name,description,goal,exploration_id,status,company_id,llm_profile_id,active_llm_profile_id,first_run_at,completed_at,created_at,updated_at,pinned_at)
SELECT 'Northstar external pentest',e.description,e.goal,e.id,'done',c.id,p.id,p.id,now()-interval '3 days',now()-interval '2 days',now()-interval '3 days',now()-interval '2 days',now()-interval '3 days'
FROM e,c LEFT JOIN p ON true WHERE NOT EXISTS (SELECT 1 FROM tasks WHERE exploration_id=e.id);

WITH e AS (SELECT id FROM explorations WHERE description='External assessment of the customer portal and public API')
INSERT INTO exploration_nodes(exploration_id,kind,payload,priority,state,origin,owner,completed_at,created_at)
SELECT e.id,v.kind,v.payload::jsonb,v.priority,v.state,v.origin,v.owner,now()-interval '2 days',now()-interval '3 days'
FROM e CROSS JOIN (VALUES
 ('goal','{"text":"Map the exposed attack surface"}',10,'met','planner','planner'),
 ('intent','{"text":"Enumerate API authorization boundaries"}',9,'done','planner','worker-1'),
 ('intent','{"text":"Validate server-side request handling"}',8,'done','planner','worker-2'),
 ('fact','{"text":"Order identifiers are sequential and tenant ownership is not enforced"}',7,'confirmed','worker-1','worker-1'),
 ('finding','{"text":"Cross-tenant order disclosure through broken object authorization"}',10,'confirmed','worker-1','worker-1')
) AS v(kind,payload,priority,state,origin,owner)
WHERE NOT EXISTS (SELECT 1 FROM exploration_nodes n WHERE n.exploration_id=e.id);

WITH t AS (SELECT id,exploration_id FROM tasks WHERE name='Northstar external pentest'),
     n AS (SELECT id,exploration_id FROM exploration_nodes WHERE kind='finding' AND payload->>'text' LIKE 'Cross-tenant%')
INSERT INTO findings(task_id,node_id,vulnclass,name,severity,summary,evidence,worker,asset_ids,status,report,created_at)
SELECT t.id,n.id,'CWE-639','Broken object level authorization exposes customer orders','high',
 'The order detail endpoint accepts identifiers belonging to other tenants without verifying ownership.',
 'Authenticated requests for /v1/orders/10482 and /v1/orders/10483 returned records assigned to different tenant identifiers.',
 'worker-1',COALESCE((SELECT jsonb_agg(id::text) FROM assets WHERE url LIKE '%/orders/%'),'[]'::jsonb),'confirmed',
 '## Impact\nAn authenticated customer can enumerate and retrieve orders belonging to other organizations.\n\n## Remediation\nEnforce tenant ownership in the data-access query and return a uniform not-found response.',now()-interval '2 days'
FROM t JOIN n ON n.exploration_id=t.exploration_id
WHERE NOT EXISTS (SELECT 1 FROM findings WHERE name='Broken object level authorization exposes customer orders');

WITH t AS (SELECT id,exploration_id FROM tasks WHERE name='Northstar external pentest')
INSERT INTO findings(task_id,vulnclass,name,severity,summary,evidence,worker,asset_ids,status,report,created_at)
SELECT t.id,'CWE-918','Webhook validation permits internal network requests','critical',
 'The webhook verification endpoint follows user-controlled URLs and can reach internal HTTP services.',
 'A callback to the link-local metadata address produced a distinct successful response and returned instance metadata headers.',
 'worker-2','[]'::jsonb,'confirmed','## Impact\nAttackers can access internal services and cloud instance metadata.\n\n## Remediation\nAllowlist callback destinations and block private, loopback, and link-local address ranges after DNS resolution.',now()-interval '2 days 2 hours'
FROM t WHERE NOT EXISTS (SELECT 1 FROM findings WHERE name='Webhook validation permits internal network requests');

WITH t AS (SELECT id FROM tasks WHERE name='Northstar external pentest')
INSERT INTO findings(task_id,vulnclass,name,severity,summary,evidence,worker,asset_ids,status,report,created_at)
SELECT t.id,'CWE-200','Public response discloses framework version','informational',
 'The public health endpoint returns an exact application framework version in a response header, but no exploitable weakness was demonstrated.',
 'GET /health returned HTTP 200 with X-Powered-By: ExampleFramework/4.2.1. No vulnerable behavior was observed during verification.',
 'worker-1','[]'::jsonb,'confirmed','## Observation\nThe public health endpoint exposes an exact framework version.\n\n## Impact\nThis assists technology fingerprinting but does not demonstrate direct exploitability.\n\n## Remediation\nRemove unnecessary version-bearing headers from public responses.',now()-interval '2 days 1 hour'
FROM t WHERE NOT EXISTS (SELECT 1 FROM findings WHERE name='Public response discloses framework version');

WITH e AS (SELECT id FROM explorations WHERE description='External assessment of the customer portal and public API')
INSERT INTO activity(exploration_id,worker,kind,summary,detail,input_tokens,output_tokens,created_at)
SELECT e.id,v.worker,v.kind,v.summary,v.detail,v.it,v.ot,v.ts FROM e CROSS JOIN (VALUES
 ('planner','result','Attack surface mapped','Prioritized authorization and webhook validation paths.',1840,420,now()-interval '2 days 8 hours'),
 ('worker-1','tool_use','Requesting adjacent order identifier','GET https://api.northstar-commerce.example/v1/orders/10483',NULL,NULL,now()-interval '2 days 7 hours'),
 ('worker-1','result','Authorization weakness confirmed','Cross-tenant order record returned with HTTP 200.',2240,610,now()-interval '2 days 6 hours'),
 ('worker-2','result','Server-side request forgery confirmed','Link-local metadata response observed through webhook validator.',3180,760,now()-interval '2 days 3 hours')
) AS v(worker,kind,summary,detail,it,ot,ts)
WHERE NOT EXISTS (SELECT 1 FROM activity a WHERE a.exploration_id=e.id);

INSERT INTO conversations(agent_key,title,pinned_at,created_at)
SELECT 'assistant','Assessment follow-up and remediation review',now()-interval '1 day',now()-interval '2 days'
WHERE NOT EXISTS (SELECT 1 FROM conversations WHERE title='Assessment follow-up and remediation review');
WITH c AS (SELECT id FROM conversations WHERE title='Assessment follow-up and remediation review')
INSERT INTO conversation_activities(conversation_id,worker,kind,summary,detail,created_at)
SELECT c.id,v.worker,'message',v.summary,v.detail,v.ts FROM c CROSS JOIN (VALUES
 ('user','Summarize the highest-risk findings','Focus on business impact and immediate containment actions.',now()-interval '1 day 4 hours'),
 ('assistant','Prioritize SSRF containment and tenant authorization','Block private address ranges at the webhook boundary, rotate exposed metadata credentials, and enforce tenant-scoped database queries for every order lookup.',now()-interval '1 day 4 hours'+interval '2 minutes')
) AS v(worker,summary,detail,ts)
WHERE NOT EXISTS (SELECT 1 FROM conversation_activities a WHERE a.conversation_id=c.id);

COMMIT;
