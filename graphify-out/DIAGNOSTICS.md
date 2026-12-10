[graphify] MultiDiGraph edge-collapse diagnostic
input: <in-memory>
input_stage: provided JSON (normal graph.json is post-build)
effective_directed: <direct-call>
nodes: 652
unverified_code_nodes: 0
raw_edges: 2084
valid_candidate_edges: 2084
missing_endpoint_edges: 0
dangling_endpoint_edges: 0
external_reference_edges: 0
self_loop_edges: 0
exact_duplicate_edges: 3
directed_unique_endpoint_pairs: 2056
directed_same_endpoint_collapsed_edges: 28
undirected_unique_endpoint_pairs: 2050
undirected_same_endpoint_collapsed_edges: 34
same_endpoint_group_count: 22
relation_variant_groups: 1
source_file_variant_groups: 0
source_location_variant_groups: 13
context_variant_groups: 5
post_build_graph_type: Graph
post_build_edges: 2050
producer_suppression_sites: 12
producer_suppression_examples:
  - L1830 seen_ids arity=unknown
  - L2394 seen_ids arity=unknown
  - L2396 seen_doc_refs arity=unknown
  - L3063 seen_ids arity=unknown
  - L3210 seen_ids arity=unknown
  - L4351 seen_keys arity=unknown
  - L4537 seen_keys arity=unknown
  - L8005 seen_ids arity=unknown
examples:
  - userclient_service -> go_type_sync_mutex edges=5 relations=['references'] locations=['L20', 'L21', 'L30', 'L33', 'L38'] contexts=['field']
  - userclient_explorestate -> userclient_branch edges=3 relations=['references'] locations=['L60', 'L61', 'L66'] contexts=['field']
  - userclient_message -> userclient_object edges=3 relations=['references'] locations=['L30', 'L31', 'L33'] contexts=['field']
  - readme_document -> docs_telegram_mcp_document edges=3 relations=['references'] locations=['L47', 'L94', 'L99'] contexts=['']
  - internal_agentmcp_server_go_agentmcp_args -> agentmcp_resolutionaction edges=2 relations=['references'] locations=['L33', 'L34'] contexts=['field']
note: normal graph.json is post-build; raw producer loss must be measured earlier.
