let s:runs = {}
let s:snapshots = {}
let s:latest = {}
let s:last = {}
let s:catalog = {}
let s:catalog_request = 0
let s:selection = v:null

function! s:Info(text) abort
  echomsg 'Ferret: ' . a:text
endfunction

function! s:Error(text) abort
  echohl ErrorMsg
  echomsg 'Ferret: ' . a:text
  echohl None
endfunction

function! s:Options() abort
  let options = get(g:, 'ferret', {})
  if type(options) != v:t_dict
    throw 'g:ferret must be a Dictionary'
  endif
  return options
endfunction

function! s:String(options, name) abort
  let value = get(a:options, a:name, '')
  if type(value) != v:t_string
    throw a:name . ' must be a String'
  endif
  return value
endfunction

function! s:Path(value) abort
  return empty(a:value) ? '' : fnamemodify(a:value, ':p')
endfunction

function! s:Config(options) abort
  let path = s:String(a:options, 'daemon_path')
  let endpoint = s:String(a:options, 'daemon_endpoint')
  let bundled = empty(path) && empty(endpoint)
  return {'executable': bundled ? ferret#rpc#binary('ferretd') : s:Path(path),
        \ 'bundled': bundled ? v:true : v:false, 'config_path': s:Path(s:String(a:options, 'runtime_config')),
        \ 'endpoint': endpoint, 'token_env': s:String(a:options, 'daemon_token_env')}
endfunction

function! s:Bridge(options) abort
  let path = s:String(a:options, 'bridge_path')
  return empty(path) ? ferret#rpc#binary('ferret-vim-bridge') : s:Path(path)
endfunction

function! s:Selection(options) abort
  return s:selection is v:null ? s:String(a:options, 'runtime') : s:selection
endfunction

function! ferret#runtime#run(save) abort
  try
    call ferret#runtime#start(a:save, {})
  catch
    call s:Error(v:exception)
  endtry
endfunction

function! s:Save(buffer, path) abort
  let tick = b:changedtick
  try
    silent write
  catch
    throw 'Could not save the Ferret buffer: ' . v:exception
  endtry
  if a:buffer != bufnr() || expand('%:p') !=# a:path || getbufvar(a:buffer, '&modified')
    throw 'The Ferret buffer changed while saving; save it and run again'
  endif
  " Vim restores 'modified' after BufWritePost, even when a hook edits the
  " buffer. The ordinary write itself advances changedtick once.
  if b:changedtick > tick + 1 || exists('#BufWriteCmd')
    let saved = readfile(a:path)
    if !empty(&l:fileencoding) && &l:fileencoding !=# &encoding
      call map(saved, {_, line -> iconv(line, &l:fileencoding, &encoding)})
    endif
    if saved !=# getline(1, '$')
      setlocal modified
      throw 'The Ferret buffer changed while saving; save it and run again'
    endif
  endif
endfunction

function! ferret#runtime#launch_input(save, overrides, verb) abort
  let source = bufnr()
  if &l:filetype !=# 'ferret' || &l:buftype !=# ''
    throw a:verb . ' requires a Ferret file buffer'
  endif
  let path = expand('%:p')
  if empty(path)
    throw 'Save the Ferret buffer to a .fql file first'
  endif
  if &l:modified
    if !a:save
      throw 'Save this buffer with :w or use :Ferret' . a:verb . '! to save and ' . tolower(a:verb)
    endif
    call s:Save(source, path)
  endif
  if path !~# '\.fql$' || !filereadable(path)
    throw 'Save the Ferret buffer to a readable .fql file first'
  endif

  let defaults = get(b:, 'ferret_run', {})
  if type(defaults) != v:t_dict
    throw 'b:ferret_run must be a Dictionary'
  endif
  let settings = extend(copy(defaults), a:overrides)
  let bindings = get(settings, 'parameters', {})
  if type(bindings) != v:t_dict
    throw 'Run parameters must be a Dictionary'
  endif
  let options = s:Options()
  let bridge = s:Bridge(options)
  let config = s:Config(options)
  let workspace = s:String(options, 'workspace_root')
  let params = {'config': config, 'path': path, 'cwd': getcwd(),
        \ 'workspace': s:Path(workspace), 'workspaceSetting': workspace, 'bindings': bindings,
        \ 'runtime': get(settings, 'runtime', s:Selection(options)),
        \ 'workingDirectory': s:String(settings, 'working_directory')}
  return [bridge, params]
endfunction

function! ferret#runtime#submit(bridge, params, method, id, Callback) abort
  let params = a:params
  let id = a:id
  let directory = tempname()
  if !mkdir(directory, '', 0700)
    throw 'Could not create a private directory for the saved source'
  endif
  let params.snapshot = directory . '/ferret-saved-source'
  let s:snapshots[id] = params.snapshot
  let sent = 0
  try
    if writefile(readblob(params.path), params.snapshot) != 0
      throw 'Could not snapshot the saved Ferret source'
    endif
    if a:method ==# 'debug.launch'
      call ferret#debug#check_snapshot(params.snapshot)
    endif
    call ferret#rpc#send(a:bridge, id, a:method, params, function('s:LaunchReply', [id, a:Callback]))
    let sent = 1
  finally
    if !sent
      call s:ReleaseSnapshot(id)
    endif
  endtry
endfunction

function! s:LaunchReply(id, Callback, result, error) abort
  call s:ReleaseSnapshot(a:id)
  call call(a:Callback, [a:result, a:error])
endfunction

function! ferret#runtime#start(save, overrides) abort
  let source = bufnr()
  let previous = get(s:latest, source, {})
  if !empty(previous) && has_key(s:runs, previous.id)
    throw 'This Ferret file already has an active run'
  endif
  let [bridge, params] = ferret#runtime#launch_input(a:save, a:overrides, 'Run')
  let id = ferret#rpc#next()
  let record = {'id': id, 'source': source, 'path': params.path, 'bridge': bridge, 'admitted': 0,
        \ 'revision': string(b:changedtick), 'state': 'starting', 'terminal': {}, 'output': get(previous, 'output', -1)}
  call ferret#runtime#submit(bridge, params, 'run', id, function('s:RunReply', [id]))
  let s:runs[id] = record
  let s:latest[source] = record
  let s:last = record
  call s:Render(record)
  return id
endfunction

function! s:ReleaseSnapshot(id) abort
  if has_key(s:snapshots, a:id)
    let path = s:snapshots[a:id]
    let directory = fnamemodify(path, ':h')
    if (!empty(getftype(path)) && delete(path) != 0) || (isdirectory(directory) && delete(directory, 'd') != 0)
      call s:Error('Could not remove saved source snapshot ' . path)
    else
      call remove(s:snapshots, a:id)
    endif
  endif
endfunction

function! s:RunReply(id, result, error) abort
  if !empty(a:error)
    call s:Finish(a:id, {'outcome': 'failed', 'kind': 'connection', 'text': a:error})
  endif
endfunction

function! ferret#runtime#event(packet) abort
  let id = get(a:packet, 'run', 0)
  if !has_key(s:runs, id)
    return
  endif
  if a:packet.event ==# 'admitted'
    let record = s:runs[id]
    let record.admitted = 1
    let record.runtime = a:packet.result.runtime
    let record.provider = a:packet.result.provider
    if record.state !=# 'cancelling'
      let record.state = 'running'
    endif
    call s:Render(record)
  elseif a:packet.event ==# 'terminal'
    let result = get(a:packet, 'result', {})
    if !empty(get(a:packet, 'error', ''))
      let result = {'outcome': 'failed', 'kind': 'connection', 'text': a:packet.error}
    endif
    call s:Finish(id, result)
  endif
endfunction

function! s:Finish(id, result) abort
  if !has_key(s:runs, a:id)
    return
  endif
  let record = remove(s:runs, a:id)
  let record.terminal = a:result
  let record.state = a:result.outcome
  call s:Render(record)
  call s:Info('Run ' . record.state . ' for ' . fnamemodify(record.path, ':t') . ' (:FerretOutput)')
endfunction

function! ferret#runtime#disconnected(message) abort
  let s:catalog = {}
  let s:catalog_request += 1
  for id in keys(s:runs)
    call s:Finish(id, {'outcome': 'failed', 'kind': 'bridge-terminated', 'text': a:message})
  endfor
endfunction

function! s:CancelReply(id, result, error) abort
  if !empty(a:error) && has_key(s:runs, a:id)
    call s:Error(a:error)
  elseif has_key(s:runs, a:id) && get(a:result, 'requested', 0)
    let s:runs[a:id].cancel_requested = 1
  endif
endfunction

function! ferret#runtime#cancel_id(id) abort
  if !has_key(s:runs, a:id)
    return
  endif
  let record = s:runs[a:id]
  if record.state !=# 'cancelling'
    call ferret#rpc#send(record.bridge, ferret#rpc#next(), 'cancel', {'run': a:id}, function('s:CancelReply', [a:id]))
    let record.state = 'cancelling'
    call s:Render(record)
  endif
endfunction

function! s:Current() abort
  let source = get(b:, 'ferret_output_source', bufnr())
  return get(s:latest, source, {})
endfunction

function! ferret#runtime#cancel() abort
  try
    let record = s:Current()
    if empty(record) && !exists('b:ferret_output_source') && &l:filetype !=# 'ferret'
      if len(s:runs) > 1
        throw 'Switch to the Ferret source or output buffer for the run to cancel'
      endif
      let record = get(values(s:runs), 0, {})
    endif
    if empty(record) || !has_key(s:runs, record.id)
      throw 'No active Ferret run for this buffer'
    endif
    call ferret#runtime#cancel_id(record.id)
  catch
    call s:Error(v:exception)
  endtry
endfunction

function! ferret#runtime#close_buffer(buffer) abort
  if !has_key(s:latest, a:buffer)
    return
  endif
  let record = remove(s:latest, a:buffer)
  try
    call ferret#runtime#cancel_id(record.id)
  catch
    call s:Error(v:exception)
  endtry
endfunction

function! ferret#runtime#shutdown() abort
  let err = ferret#rpc#shutdown()
  for id in keys(s:snapshots)
    call s:ReleaseSnapshot(id)
  endfor
  if !empty(err)
    call s:Error(err)
  endif
  return err
endfunction

function! ferret#runtime#observation(id) abort
  if has_key(s:runs, a:id)
    return deepcopy(s:runs[a:id])
  endif
  for record in values(s:latest) + [s:last]
    if get(record, 'id', -1) == a:id
      return deepcopy(record)
    endif
  endfor
  return {}
endfunction

function! ferret#runtime#processes(Callback) abort
  call ferret#rpc#send(s:Bridge(s:Options()), ferret#rpc#next(), 'processes', {}, a:Callback)
endfunction

function! s:CatalogResponse(request, Callback, result, error) abort
  if a:request != s:catalog_request
    call call(a:Callback, [{}, 'Runtime request was superseded'])
    return
  endif
  if empty(a:error)
    let s:catalog = a:result
  elseif a:error !~? 'reload blocked'
    let s:catalog = {}
  endif
  let catalog = deepcopy(s:catalog)
  let catalog.selection = s:Selection(s:Options())
  let catalog.diagnostic = a:error
  if !empty(a:error) && a:error !~? 'reload blocked'
    let catalog.default = ''
    let catalog.entries = []
  endif
  call call(a:Callback, [catalog, a:error])
endfunction

function! ferret#runtime#catalog(reload, Callback) abort
  let options = s:Options()
  let id = ferret#rpc#next()
  let s:catalog_request = id
  call ferret#rpc#send(s:Bridge(options), id, a:reload ? 'reload' : 'discover', s:Config(options),
        \ function('s:CatalogResponse', [id, a:Callback]))
endfunction

function! ferret#runtime#select(name) abort
  if !empty(a:name) && empty(filter(copy(get(s:catalog, 'entries', [])), {_, entry -> entry.Name ==# a:name}))
    throw 'Runtime is unavailable: ' . a:name
  endif
  let s:selection = a:name
  return a:name
endfunction

function! s:ShowCatalog(name, catalog, error) abort
  if !empty(a:error)
    if a:error !=# 'Runtime request was superseded'
      call s:Error(a:error)
    endif
    return
  endif
  try
    if !empty(a:name)
      call ferret#runtime#select(a:name)
      call s:Info('Selected runtime ' . a:name)
      return
    endif
    let selected = empty(a:catalog.selection) ? 'daemon default' : a:catalog.selection
    let names = map(copy(a:catalog.entries), {_, entry -> entry.Name})
    if !empty(a:catalog.selection) && index(names, a:catalog.selection) < 0
      let selected .= ' (unavailable)'
    endif
    call s:Info('Selected: ' . selected . ' | Default: ' . a:catalog.default)
    for entry in a:catalog.entries
      echomsg '  ' . entry.Name . ' [' . entry.Provider . '] ' . entry.Label
    endfor
  catch
    call s:Error(v:exception)
  endtry
endfunction

function! ferret#runtime#runtimes(reset, name) abort
  try
    if a:reset
      if !empty(a:name)
        throw 'Use :FerretRuntimes! without a name to follow the daemon default'
      endif
      call ferret#runtime#select('')
    endif
    call ferret#runtime#catalog(0, function('s:ShowCatalog', [a:name]))
  catch
    call s:Error(v:exception)
  endtry
endfunction

function! ferret#runtime#reload() abort
  try
    call ferret#runtime#catalog(1, function('s:ShowCatalog', ['']))
  catch
    call s:Error(v:exception)
  endtry
endfunction

function! ferret#runtime#complete(lead, line, pos) abort
  let names = map(copy(get(s:catalog, 'entries', [])), {_, entry -> entry.Name})
  return filter(names, {_, name -> stridx(name, a:lead) == 0})
endfunction

function! s:Render(record) abort
  let buffer = a:record.output
  if buffer <= 0 || !bufexists(buffer) || getbufvar(buffer, '&buftype') !=# 'nofile'
        \ || getbufvar(buffer, 'ferret_output_source', -1) != a:record.source
    return
  endif
  if get(get(s:latest, a:record.source, a:record), 'id', -1) != a:record.id
    return
  endif
  let r = a:record.terminal
  let kind = get(r, 'kind', a:record.state)
  let lines = ['Ferret ' . kind, a:record.path]
  let runtime = get(r, 'runtime', get(a:record, 'runtime', ''))
  if !empty(runtime)
    call add(lines, 'Runtime: ' . runtime . ' [' . get(r, 'provider', get(a:record, 'provider', '')) . ']')
  endif
  if !empty(get(r, 'text', ''))
    call extend(lines, [''] + split(r.text, "\n", 1))
  endif
  if get(r, 'result_present', 0)
    call extend(lines, ['', get(r, 'outcome', '') ==# 'failed' ? 'Partial output:' : 'Result:'])
    if !empty(get(r, 'result', ''))
      call extend(lines, split(r.result, "\n", 1))
    endif
    if get(r, 'truncated', 0)
      call add(lines, '[Result truncated by the Vim display limit]')
    endif
  endif
  call setbufvar(buffer, '&modifiable', 1)
  try
    call setbufline(buffer, 1, lines)
    if len(getbufline(buffer, len(lines)+1)) > 0
      call deletebufline(buffer, len(lines)+1, '$')
    endif
  finally
    call setbufvar(buffer, '&modified', 0)
    call setbufvar(buffer, '&modifiable', 0)
  endtry
endfunction

function! ferret#runtime#output() abort
  let record = s:Current()
  if exists('*ferret#debug#output') && ferret#debug#output(get(record, 'id', 0))
    return
  endif
  if empty(record)
    let record = s:last
  endif
  if empty(record)
    call s:Info('There is no execution output yet')
    return
  endif
  if record.output > 0 && bufexists(record.output) && getbufvar(record.output, 'ferret_output_source', -1) == record.source
    let win = bufwinid(record.output)
    if win > 0
      call win_gotoid(win)
    else
      execute 'botright 12sbuffer ' . record.output
    endif
  else
    botright 12new
    setlocal buftype=nofile bufhidden=hide noswapfile nobuflisted nowrap
    let b:ferret_output_source = record.source
    let record.output = bufnr()
  endif
  call s:Render(record)
endfunction
