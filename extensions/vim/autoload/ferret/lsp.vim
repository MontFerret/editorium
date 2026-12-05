" Private stdio connection to the Ferret language service.
let s:job = v:null
let s:retiring = v:null
let s:generation = 0
let s:next = 0
let s:pending = {}
let s:capabilities = {}
let s:closing = 0
let s:failure = ''
let s:stderr = ''
let s:max_pending = 24

function! ferret#lsp#status() abort
  let running = type(s:job) == v:t_job && job_status(s:job) ==# 'run'
  return {'pid': running ? job_info(s:job).process : 0,
        \ 'generation': s:generation, 'capabilities': s:capabilities, 'failure': s:failure}
endfunction

function! s:Send(packet) abort
  let body = json_encode(extend({'jsonrpc': '2.0'}, a:packet))
  call ch_sendraw(job_getchannel(s:job), "Content-Length: " . strlen(body) . "\r\n\r\n" . body)
endfunction

function! ferret#lsp#notify(method, params) abort
  call s:Send({'method': a:method, 'params': a:params})
endfunction

" An overdue Vim timer can run before a channel callback that was ready while
" a shell command blocked the editor. Allow a responsive event-loop turn first.
function! ferret#lsp#watch(Callback) abort
  let watch = {}
  let watch.timer = timer_start(8000, function('s:Confirm', [watch, a:Callback, []]))
  return watch
endfunction

function! s:Confirm(watch, Callback, since, timer) abort
  if empty(a:since) || reltimefloat(reltime(a:since)) > 0.2
    let a:watch.timer = timer_start(50, function('s:Confirm', [a:watch, a:Callback, reltime()]))
  else
    call a:Callback(a:timer)
  endif
endfunction

function! ferret#lsp#request(method, params, Callback) abort
  if len(s:pending) >= s:max_pending && !(s:closing && a:method ==# 'shutdown')
    return 0
  endif
  let s:next += 1
  let id = s:next
  let watch = ferret#lsp#watch(function('s:Timeout', [s:generation, id, a:method]))
  let s:pending[id] = {'callback': a:Callback, 'watch': watch}
  try
    call s:Send({'id': id, 'method': a:method, 'params': a:params})
  catch
    call timer_stop(watch.timer)
    call remove(s:pending, id)
    throw 'Ferret language server request failed: ' . v:exception
  endtry
  return id
endfunction

function! ferret#lsp#cancel(id) abort
  if has_key(s:pending, a:id) && type(s:pending[a:id].callback) == v:t_func
    " Keep the slot until the peer settles the request, even after cancellation.
    let s:pending[a:id].callback = v:null
    try
      call ferret#lsp#notify('$/cancelRequest', {'id': a:id})
    catch
      call s:Fail('Ferret language server disconnected')
    endtry
  endif
endfunction

function! s:Timeout(generation, id, method, timer) abort
  if a:generation == s:generation && has_key(s:pending, a:id) && s:pending[a:id].watch.timer == a:timer
    call s:Fail('Ferret language server timed out on ' . a:method)
  endif
endfunction

function! s:Receive(generation, channel, packet) abort
  if a:generation != s:generation
    return
  endif
  if has_key(a:packet, 'method')
    if has_key(a:packet, 'id')
      call s:Send({'id': a:packet.id, 'error': {'code': -32601, 'message': 'Method not supported'}})
    elseif !s:closing && a:packet.method ==# 'textDocument/publishDiagnostics'
      call ferret#language#publication(a:packet.params)
    endif
  elseif has_key(a:packet, 'id') && has_key(s:pending, a:packet.id)
    let request = remove(s:pending, a:packet.id)
    call timer_stop(request.watch.timer)
    if type(request.callback) == v:t_func
      let error = has_key(a:packet, 'error') ? get(a:packet.error, 'message', 'Language server error') : ''
      call request.callback(get(a:packet, 'result', v:null), error)
    endif
    if !s:closing && a:generation == s:generation
      call ferret#language#available()
    endif
  endif
endfunction

function! s:Initialized(result, error) abort
  if s:closing
    return
  endif
  let caps = type(a:result) == v:t_dict ? get(a:result, 'capabilities', {}) : {}
  let sync = get(caps, 'textDocumentSync', {})
  if !empty(a:error) || type(sync) != v:t_dict || get(sync, 'change', 0) != 1
        \ || !get(sync, 'openClose', 0) || get(caps, 'positionEncoding', 'utf-16') !=# 'utf-16'
    call s:Fail('Ferret language server initialization failed: ' .
          \ (empty(a:error) ? 'expected full document synchronization and UTF-16 positions' : a:error))
    return
  endif
  let s:capabilities = caps
  call ferret#lsp#notify('initialized', {})
  call ferret#language#ready()
endfunction

function! s:Log(generation, channel, line) abort
  if a:generation == s:generation && !empty(a:line)
    let s:stderr = strpart(a:line, 0, 512)
  endif
endfunction

function! s:Closed(generation, channel) abort
  if a:generation == s:generation && !s:closing
    call s:Fail('Ferret language server disconnected' . (empty(s:stderr) ? '' : ': ' . s:stderr))
  endif
endfunction

function! s:Reset() abort
  let s:generation += 1
  for request in values(s:pending)
    call timer_stop(request.watch.timer)
  endfor
  let s:pending = {}
  let s:capabilities = {}
  let s:job = v:null
  let s:stderr = ''
  let s:closing = 0
endfunction

function! s:Fail(message) abort
  let job = s:job
  call s:Reset()
  if type(job) == v:t_job && job_status(job) ==# 'run'
    call job_stop(job, 'kill')
    let s:retiring = job
  endif
  let s:failure = a:message
  echomsg s:failure
  call ferret#language#lost()
endfunction

function! ferret#lsp#fail(message) abort
  call s:Fail(a:message)
endfunction

function! ferret#lsp#start(path) abort
  if !empty(s:failure) || type(s:job) == v:t_job
    return
  endif
  let s:generation += 1
  let s:job = job_start([a:path, 'lsp'], {'in_mode': 'raw', 'out_mode': 'lsp', 'err_mode': 'nl',
        \ 'stoponexit': 'kill', 'noblock': 1,
        \ 'out_cb': function('s:Receive', [s:generation]),
        \ 'err_cb': function('s:Log', [s:generation]), 'close_cb': function('s:Closed', [s:generation])})
  if job_status(s:job) ==# 'fail'
    call s:Fail('Could not start Ferret language server: ' . a:path)
    return
  endif
  try
    call ferret#lsp#request('initialize', {'processId': getpid(), 'capabilities': {
          \ 'textDocument': {'publishDiagnostics': {'versionSupport': v:true},
          \ 'semanticTokens': {'requests': {'full': v:true}, 'tokenTypes': [], 'tokenModifiers': [], 'formats': ['relative']}}}},
          \ function('s:Initialized'))
  catch
    call s:Fail(v:exception)
  endtry
endfunction

function! s:Exit(result, error) abort
  call s:Send({'method': 'exit'})
endfunction

function! s:WaitExit(job) abort
  let start = reltime()
  while job_status(a:job) ==# 'run' && reltimefloat(reltime(start)) < 0.35
    sleep 5m
  endwhile
endfunction

function! ferret#lsp#stop() abort
  let job = s:job
  let s:closing = 1
  if type(job) == v:t_job && job_status(job) ==# 'run'
    try
      if !empty(s:capabilities)
        call ferret#lsp#request('shutdown', v:null, function('s:Exit'))
        call s:WaitExit(job)
      endif
    finally
      if job_status(job) ==# 'run'
        call job_stop(job, 'kill')
        let s:retiring = job
      endif
      call s:Reset()
    endtry
  else
    call s:Reset()
  endif
  if type(s:retiring) == v:t_job
    call s:WaitExit(s:retiring)
    if job_status(s:retiring) ==# 'run'
      throw 'Ferret language server did not exit'
    endif
    let s:retiring = v:null
  endif
  let s:failure = ''
endfunction
