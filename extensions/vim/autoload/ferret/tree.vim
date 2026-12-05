" Every node belongs to a single presentation. A replaced tree cannot receive
" callbacks from the old presentation, even when the frame is selected again.
function! s:Node(raw) abort
  return {'raw': a:raw, 'children': [], 'open': 0, 'loading': 0, 'epoch': 0, 'offset': 0, 'error': ''}
endfunction

function! s:Current(r, view, roots, generation, frame) abort
  return get(a:r.trees, a:view, v:null) is a:roots && a:r.frame == a:frame && a:r.generation == a:generation
endfunction

function! ferret#tree#scopes(r) abort
  let roots = []
  let a:r.trees.variables = roots
  call ferret#debug#send(a:r, 'scopes', {'view':'variables'}, function('s:Scopes',[a:r,roots,a:r.generation,a:r.frame]))
endfunction

function! s:Scopes(r, roots, generation, frame, result, error) abort
  if !s:Current(a:r, 'variables', a:roots, a:generation, a:frame) | return | endif
  if !empty(a:error)
    call add(a:roots, s:Node({'name': a:error}))
  else
    for scope in a:result.scopes | call add(a:roots, s:Node(scope)) | endfor
  endif
  call ferret#debug#render(a:r)
endfunction

function! ferret#tree#evaluate(r, view, expr) abort
  let roots = a:r.trees[a:view]
  let node = s:Node({'name': a:expr})
  let node.expression = a:expr
  call add(roots, node)
  let action = a:view ==# 'watches' ? 'watch' : 'evaluate'
  call ferret#debug#send(a:r,action,{'expression':a:expr,'view':a:view},
        \ function('s:Evaluated',[a:r,a:view,roots,a:r.generation,a:r.frame,node]))
endfunction

function! s:Evaluated(r, view, roots, generation, frame, node, result, error) abort
  if !s:Current(a:r,a:view,a:roots,a:generation,a:frame) | return | endif
  let a:node.error = a:error
  if empty(a:error)
    let a:node.raw = extend(copy(a:result), {'name': a:node.expression, 'value': a:result.result})
  endif
  call ferret#debug#render(a:r)
endfunction

function! ferret#tree#flatten(rows, nodes, depth) abort
  let prefix = repeat('  ', a:depth)
  for node in a:nodes
    let v = node.raw
    let label = prefix . (get(v,'variablesReference',0)>0 ? (node.open ? '- ' : '+ ') : '  ') . v.name
    if has_key(v, 'type') | let label .= ' (' . v.type . ')' | endif
    if has_key(v, 'value') | let label .= ' = ' . v.value | endif
    if !empty(node.error) | let label .= '  ' . node.error | endif
    if node.loading | let label .= ' [loading]' | endif
    let row = {'label': label, 'node': node, 'depth': a:depth}
    if has_key(node,'expression') | let row.expression=node.expression | endif
    call add(a:rows,row)
    if node.open
      if node.offset>0 | call add(a:rows,{'label':prefix . '  Previous page','node':node,'page':max([0,node.offset-100])}) | endif
      call ferret#tree#flatten(a:rows,node.children,a:depth+1)
      if get(node,'more',0) | call add(a:rows,{'label':prefix . '  More…','node':node,'page':node.offset+len(node.children)}) | endif
    endif
  endfor
endfunction

function! s:Discard(r, view, node) abort
  let a:node.epoch += 1
  if a:node.loading
    call ferret#debug#send(a:r, 'cancelRead', {'view':a:view, 'target':a:node.ticket}, function('ferret#debug#report'))
  endif
  for child in a:node.children
    call s:Discard(a:r, a:view, child)
  endfor
  let a:node.loading = 0
  let a:node.children = []
endfunction

function! ferret#tree#activate(r, view, row) abort
  let node = a:row.node
  if get(node.raw,'variablesReference',0)<=0 | return | endif
  if node.open && !has_key(a:row,'page')
    call s:Discard(a:r, a:view, node)
    let node.open = 0
    call ferret#debug#render(a:r)
    return
  endif
  if get(a:row,'depth',0)>=32 || len(getbufvar(a:r.views[a:view],'ferret_debug_rows',[]))>2000
    throw 'Collapse another branch before expanding more debugger values'
  endif
  let v = node.raw
  let filter = get(v,'namedVariables',-1)==0 ? 'indexed' : get(v,'indexedVariables',-1)==0 ? 'named' : ''
  let total = empty(filter) ? -1 : get(v,filter . 'Variables',-1)
  let start = get(a:row,'page',0)
  let limit = total<0 ? 100 : min([100,total-start])
  if limit<=0 | return | endif
  call s:Discard(a:r, a:view, node)
  let node.open=1
  let node.loading=1
  let node.offset=start
  let node.error=''
  let node.children=[]
  let node.more=0
  let args = {'reference':v.variablesReference,'start':start,'count':limit,'filter':filter,'view':a:view}
  let node.request = copy(args)
  let node.ticket = ferret#debug#send(a:r,'variables',args,
        \ function('s:Page',[a:r,a:view,a:r.trees[a:view],a:r.generation,a:r.frame,node,node.epoch,total,limit]))
  call ferret#debug#render(a:r)
endfunction

function! s:Page(r, view, roots, generation, frame, node, epoch, total, limit, result, error) abort
  if a:node.epoch!=a:epoch || !s:Current(a:r,a:view,a:roots,a:generation,a:frame) | return | endif
  let a:node.loading=0
  let a:node.error=a:error
  if empty(a:error)
    let values=a:result.variables
    if len(values)>a:limit || a:total>=0 && len(values)!=a:limit
      let a:node.error='Debugger returned an incomplete or oversized page'
    else
      let a:node.children=map(copy(values),{_,v -> s:Node(v)})
      let a:node.more=a:total>=0 ? a:node.offset+len(values)<a:total : len(values)==a:limit
    endif
  endif
  call ferret#debug#render(a:r)
endfunction
