let s:operations = ['document.open', 'document.create', 'document.close', 'document.edit',
      \ 'server.status', 'server.restart', 'server.disrupt', 'shutdown',
      \ 'document.read', 'document.save', 'diagnostics', 'completion', 'completion.accept',
      \ 'hover', 'signature', 'symbols', 'definition', 'highlighting', 'format', 'configure', 'discover', 'select', 'runtime.reload',
      \ 'runtime.processes', 'execution.start', 'execution.stop']
let s:operations += ['open','launch','breakpoint','locals','stop','debug.launch','debug.breakpoints','debug.bindings',
      \ 'debug.scope','debug.control','debug.frames','debug.selectFrame','debug.evaluate','debug.expand','debug.capabilities',
      \ 'debug.watch.add','debug.watch.read','debug.watch.remove','debug.inspection.start','debug.inspection.release',
      \ 'debug.inspection.expand','debug.inspection.dismiss']
let s:runs = {}
let s:saved_revisions = {}
let s:snapshots = {}
let g:ferret = {'bridge_path': $EDITORIUM_VIM_BUILT, 'daemon_path': $FERRETD_TEST_PATH,
      \ 'workspace_root': $EDITORIUM_WORKSPACE}
if $EDITORIUM_CASE ==# 'debugger.stale-inspection'
  let $EDITORIUM_VIM_HELD_PAGE = getcwd() . '/held-page'
  call mkdir($EDITORIUM_VIM_HELD_PAGE, '', 0700)
  let g:ferret.bridge_path = $EDITORIUM_VIM_CATALOG_PROXY
endif
if $EDITORIUM_CASE ==# 'runtime.retry'
  let g:ferret.daemon_path = $EDITORIUM_VIM_CATALOG_PROXY
endif
if $EDITORIUM_CASE =~# '^language\.' && $EDITORIUM_CASE !=# 'language.file-recognition'
  let g:ferret.language_server_path = $FERRETD_TEST_PATH
endif
set hidden
runtime plugin/ferret.vim
execute 'source ' . fnameescape(expand('<sfile>:p:h') . '/language_driver.vim')

execute 'source ' . fnameescape(expand('<sfile>:p:h') . '/debug_native.vim')
execute 'source ' . fnameescape(expand('<sfile>:p:h') . '/debug_driver.vim')

function! s:Snapshot(buffer) abort
  let path = fnamemodify(bufname(a:buffer), ':p')
  let filetype = getbufvar(a:buffer, '&filetype')
  let tick = string(getbufvar(a:buffer, 'changedtick'))
  let saved = get(s:saved_revisions, a:buffer, {})
  let revision = get(saved, 'tick', '') ==# tick ? saved.revision : tick
  let source = ferret#text#source(a:buffer)
  let previous = get(s:snapshots, a:buffer, {})
  if !empty(previous) && previous.text ==# source
    let revision = previous.revision
  endif
  let snapshot = {'path': path, 'uri': ferret#text#uri(path), 'handle': string(a:buffer),
        \ 'revision': revision, 'text': source,
        \ 'language': empty(filetype) ? 'plaintext' : filetype,
        \ 'dirty': getbufvar(a:buffer, '&modified') ? v:true : v:false}
  let s:snapshots[a:buffer] = snapshot
  return snapshot
endfunction

function! s:Open(method, path) abort
  let path = fnamemodify(a:path, ':p')
  let workspace = fnamemodify($EDITORIUM_WORKSPACE, ':p')
  if stridx(path, workspace) != 0
    throw 'document is outside the attempt workspace: ' . path
  endif
  if a:method ==# 'document.create'
    if getftype(path) !=# ''
      throw 'document already exists: ' . path
    endif
    call mkdir(fnamemodify(path, ':h'), 'p')
    execute 'edit ' . fnameescape(path)
    silent write
  else
    if !filereadable(path)
      throw 'document is unreadable: ' . path
    endif
    execute 'edit ' . fnameescape(path)
  endif
  return s:Snapshot(bufnr())
endfunction

function! s:Buffer(params) abort
  let buffer = str2nr(a:params.handle)
  if !bufloaded(buffer) || s:Snapshot(buffer).revision !=# a:params.revision
    throw 'document is no longer open at the specified revision'
  endif
  return buffer
endfunction

function! s:Edit(params) abort
  let buffer = s:Buffer(a:params)
  execute 'buffer ' . buffer
  let text = a:params.text
  if has_key(a:params, 'range')
    let source = ferret#text#source(buffer)
    let first = a:params.range.start
    let last = a:params.range.end
    let start = FerretVimOffset(source, {'line': first.line, 'character': first.column})
    let end = FerretVimOffset(source, {'line': last.line, 'character': last.column})
    let text = strpart(source, 0, start) . text . strpart(source, end)
  endif
  let [lines, eol] = ferret#text#parts(text)
  call setbufline(buffer, 1, lines)
  if line('$') > len(lines)
    call deletebufline(buffer, len(lines)+1, '$')
  endif
  let &l:endofline = eol
  doautocmd TextChanged
  return s:Snapshot(buffer)
endfunction

function! s:Settle(slot, result, error) abort
  let a:slot.result = a:result
  let a:slot.error = a:error
endfunction

function! s:Await(slot) abort
  let start = reltime()
  while !has_key(a:slot, 'result') && reltimefloat(reltime(start)) < 25
    sleep 10m
  endwhile
  if !has_key(a:slot, 'result')
    throw 'Vim runtime observation timed out'
  endif
  return a:slot
endfunction

function! s:Catalog(reload) abort
  let slot = {}
  call ferret#runtime#catalog(a:reload, function('s:Settle', [slot]))
  call s:Await(slot)
  let state = slot.result
  let entries = get(state, 'entries', [])
  let saved = []
  let selection = get(state, 'selection', '')
  if !empty(selection) && empty(filter(copy(entries), {_, e -> e.Name ==# selection}))
    let description = empty(slot.error) ? 'unavailable' : 'saved selection unresolved'
    let saved = [{'name': selection, 'description': description}]
  endif
  let catalog = {'default': get(state, 'default', ''), 'entries': entries, 'saved': saved, 'diagnostic': slot.error}
  let outcome = empty(slot.error) ? 'ready' : slot.error =~? 'reload blocked' ? 'blocked' : 'failed'
  return a:reload ? {'outcome': outcome, 'catalog': catalog, 'diagnostic': slot.error} : catalog
endfunction

function! s:Processes(params) abort
  if !ferret#rpc#running()
    return []
  endif
  let slot = {}
  call ferret#runtime#processes(function('s:Settle', [slot]))
  call s:Await(slot)
  if !empty(slot.error)
    throw slot.error
  endif
  return slot.result
endfunction

function! s:Emit(event, session, data) abort
  call ch_sendraw(s:channel, json_encode({'event': a:event, 'session': a:session, 'data': a:data}) . "\n")
endfunction

function! s:Start(params) abort
  let buffer = s:Buffer(a:params)
  execute 'buffer ' . buffer
  let options = {'parameters': a:params.bindings, 'working_directory': a:params.workingDirectory}
  if has_key(a:params, 'runtime')
    let options.runtime = a:params.runtime
  endif
  try
    let before = s:Snapshot(buffer)
    let id = ferret#runtime#start(1, options)
    if before.dirty
      let s:saved_revisions[buffer] = {'tick': string(getbufvar(buffer, 'changedtick')), 'revision': before.revision}
    endif
    let s:runs[a:params.id] = {'id': id, 'source': s:Snapshot(buffer), 'admitted': 0}
  catch
    call s:Emit('execution.terminal', a:params.id, {'outcome': 'rejected', 'raw': v:exception})
  endtry
  return {'id': a:params.id}
endfunction

function! s:Drain() abort
  call FerretVimDebugDrain(function('s:Emit'))
  for [name, pending] in items(s:runs)
    let record = ferret#runtime#observation(pending.id)
    if empty(record)
      throw 'Vim lost the active execution observation ' . name
    endif
    if record.admitted && !pending.admitted
      call s:Emit('execution.admitted', name, pending.source)
      let pending.admitted = 1
    endif
    if !empty(record.terminal)
      let result = record.terminal
      let raw = get(result, 'text', '')
      let present = result.outcome ==# 'completed' && get(result, 'result_present', v:false)
      call s:Emit('execution.terminal', name, {'outcome': result.outcome, 'raw': raw,
            \ 'runtime': get(result, 'runtime', ''), 'provider': get(result, 'provider', ''),
            \ 'resultPresent': present ? v:true : v:false, 'resultText': present ? get(result, 'result', '') : ''})
      call remove(s:runs, name)
    endif
  endfor
endfunction

function! s:Dispatch(method, params) abort
  if a:method ==# 'document.open' || a:method ==# 'document.create'
    return s:Open(a:method, a:params.path)
  elseif a:method ==# 'document.edit'
    return s:Edit(a:params)
  elseif a:method ==# 'document.close'
    let buffer = s:Buffer(a:params)
    let document = s:Snapshot(buffer)
    execute 'bwipeout! ' . buffer
    call remove(s:snapshots, buffer)
    if bufexists(buffer)
      throw 'document remained open: ' . document.path
    endif
    return document
  elseif a:method ==# 'document.read'
    return s:Snapshot(s:Buffer(a:params))
  elseif a:method ==# 'document.save'
    let buffer = s:Buffer(a:params)
    execute 'buffer ' . buffer
    let revision = s:Snapshot(buffer).revision
    setlocal nofixendofline
    silent write
    let s:saved_revisions[buffer] = {'tick': string(getbufvar(buffer, 'changedtick')), 'revision': revision}
    return s:Snapshot(buffer)
  elseif a:method ==# 'server.status'
    return {'pid': $EDITORIUM_CASE =~# '^language\.' ? ferret#lsp#status().pid : ferret#rpc#pid()}
  elseif a:method ==# 'server.restart' || a:method ==# 'server.disrupt'
    return FerretVimLanguageTransition(a:method, a:params)
  elseif index(['diagnostics', 'completion', 'completion.accept', 'hover', 'signature', 'symbols',
        \ 'definition', 'highlighting', 'format'], a:method) >= 0
    let buffer = s:Buffer(a:params)
    let details = FerretVimLanguage(a:method, a:params, buffer)
    return extend(s:Snapshot(buffer), details)
  elseif a:method ==# 'configure'
    let g:ferret.runtime_config = a:params.path
    return {}
  elseif a:method ==# 'discover' || a:method ==# 'runtime.reload'
    return s:Catalog(a:method ==# 'runtime.reload')
  elseif a:method ==# 'select'
    return {'name': ferret#runtime#select(a:params.name)}
  elseif a:method ==# 'runtime.processes'
    return s:Processes(a:params)
  elseif a:method ==# 'execution.start'
    return s:Start(a:params)
  elseif a:method ==# 'execution.stop'
    let id = s:runs[a:params.id].id
    call ferret#runtime#cancel_id(id)
    let start = reltime()
    while reltimefloat(reltime(start)) < 5
      let record = ferret#runtime#observation(id)
      if get(record, 'cancel_requested', 0) || !empty(record.terminal)
        return {'id': a:params.id}
      endif
      sleep 10m
    endwhile
    throw 'Vim did not acknowledge the cancellation request'
  elseif a:method ==# 'shutdown'
    call ferret#language#stop()
    let err = ferret#runtime#shutdown()
    if !empty(err)
      throw err
    endif
    return {}
  endif
  return FerretVimDebugDrive(a:method,a:params,function('s:Emit'))
endfunction

try
  let s:channel = ch_open($EDITORIUM_BRIDGE, {'mode': 'nl', 'timeout': 40000, 'drop': 'never'})
  if ch_status(s:channel) !=# 'open'
    throw 'could not connect to the conformance bridge'
  endif
  call ch_sendraw(s:channel, json_encode({'token': $EDITORIUM_TOKEN, 'protocol': 1,
        \ 'editor': 'vim', 'version': string(v:versionlong), 'operations': s:operations}) . "\n")
  while 1
    call s:Drain()
    let s:line = ch_readraw(s:channel, {'timeout': 20})
    if empty(s:line)
      if ch_status(s:channel) !=# 'open'
        throw 'bridge disconnected before shutdown'
      endif
      sleep 10m
      continue
    endif
    let s:request = json_decode(s:line)
    let s:reply = {'id': s:request.id}
    try
      let s:reply.result = s:Dispatch(s:request.method, s:request.params)
    catch
      let s:reply.error = v:exception . ' at ' . v:throwpoint
    endtry
    call ch_sendraw(s:channel, json_encode(s:reply) . "\n")
    if s:request.method ==# 'shutdown'
      break
    endif
  endwhile
  call ch_close(s:channel)
catch
  echomsg v:exception . ' at ' . v:throwpoint
  cquit
endtry
qa!
