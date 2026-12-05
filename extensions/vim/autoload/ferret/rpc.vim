let s:root = fnamemodify(expand('<sfile>:p'), ':h:h:h')
let s:job = v:null
let s:executable = ''
let s:epoch = 0
let s:next = 0
let s:pending = {}
let s:ending = 0
let s:ready = 0
let s:diagnostic = ''
let s:version = 2

function! ferret#rpc#binary(name) abort
  return s:root . '/bin/' . a:name . (has('win32') ? '.exe' : '')
endfunction

function! s:Connect(path) abort
  if !has('job') || !has('channel') || !has('timers')
    throw 'Ferret runtime requires Vim with +job, +channel and +timers'
  endif
  if type(s:job) == v:t_job && job_status(s:job) ==# 'run'
    if a:path !=# s:executable
      throw 'The Ferret bridge path changed; restart Vim to adopt it'
    endif
    return
  endif
  if type(s:job) == v:t_job
    call s:Closed(s:epoch, job_getchannel(s:job))
  endif
  if !executable(a:path)
    throw 'Ferret bridge is missing or not executable: ' . a:path
          \ . '. Install a runtime ZIP or set g:ferret.bridge_path.'
  endif
  let s:epoch += 1
  let s:diagnostic = ''
  let s:ready = 0
  let s:job = job_start([a:path], {'in_mode': 'nl', 'out_mode': 'nl', 'err_mode': 'nl',
        \ 'out_cb': function('s:Receive', [s:epoch]), 'err_cb': function('s:Diagnostic', [s:epoch]),
        \ 'close_cb': function('s:Closed', [s:epoch])})
  if job_status(s:job) ==# 'fail'
    let s:job = v:null
    throw 'Could not start Ferret bridge: ' . a:path
  endif
  let s:executable = a:path
endfunction

function! ferret#rpc#next() abort
  let s:next += 1
  return s:next
endfunction

function! ferret#rpc#send(path, id, method, params, Callback) abort
  if s:ending
    throw 'Ferret bridge is shutting down'
  endif
  call s:Connect(a:path)
  call s:Send(a:id, a:method, a:params, a:Callback)
endfunction

function! s:Send(id, method, params, Callback) abort
  let payload = json_encode({'v': s:version, 'id': a:id, 'method': a:method, 'params': a:params})
  if strlen(payload) >= 1048576
    throw 'Ferret request exceeds the bridge message limit'
  endif
  let s:pending[a:id] = a:Callback
  try
    call ch_sendraw(job_getchannel(s:job), payload . "\n")
  catch
    call remove(s:pending, a:id)
    throw 'Could not send Ferret request: ' . v:exception
  endtry
endfunction

function! s:Receive(epoch, channel, line) abort
  if a:epoch != s:epoch || empty(a:line)
    return
  endif
  try
    let packet = json_decode(a:line)
    if type(packet) != v:t_dict || get(packet, 'v', 0) != s:version
      throw 'Incompatible Ferret bridge protocol'
    endif
    if get(packet, 'event', '') ==# 'ready'
      let s:ready = 1
    elseif !s:ready
      throw 'Missing Ferret bridge readiness message'
    elseif has_key(packet, 'id') && has_key(s:pending, packet.id)
      let Callback = remove(s:pending, packet.id)
      call call(Callback, [get(packet, 'result', v:null), get(packet, 'error', '')])
    elseif has_key(packet, 'event')
      if packet.event =~# '^debug\.'
        call ferret#debug#event(packet)
      else
        call ferret#runtime#event(packet)
      endif
    endif
  catch
    let s:diagnostic = v:exception
    call ch_close_in(a:channel)
  endtry
endfunction

function! s:Diagnostic(epoch, channel, line) abort
  if a:epoch == s:epoch
    let s:diagnostic = strpart(a:line, 0, 4096)
    if !empty(s:diagnostic)
      echomsg 'Ferret bridge: ' . s:diagnostic
    endif
  endif
endfunction

function! s:Closed(epoch, channel) abort
  if a:epoch != s:epoch
    return
  endif
  let s:job = v:null
  let message = 'Ferret bridge terminated unexpectedly'
  if !empty(s:diagnostic)
    let message .= ': ' . s:diagnostic
  endif
  let pending = s:pending
  let s:pending = {}
  for Callback in values(pending)
    call call(Callback, [v:null, message])
  endfor
  if !s:ending
    call ferret#runtime#disconnected(message)
    if exists('*ferret#debug#disconnected') | call ferret#debug#disconnected(message) | endif
  endif
endfunction

function! s:ShutdownReply(result, error) abort
  if !empty(a:error)
    let s:diagnostic = a:error
  endif
endfunction

function! ferret#rpc#shutdown() abort
  if !has('job') || type(s:job) != v:t_job
    return ''
  endif
  let s:ending = 1
  let job = s:job
  let channel = job_getchannel(job)
  try
    " An unpublished DAP launch may still own a 30-second Wire allocation.
    " Allow its remaining allocation, acknowledgment, reap, and daemon close.
    let timeout = exists('*ferret#debug#starting') && ferret#debug#starting() ? 45 : 25
    call s:Send(ferret#rpc#next(), 'shutdown', {}, function('s:ShutdownReply'))
    call ch_close_in(channel)
    let start = reltime()
    while job_status(job) ==# 'run' && reltimefloat(reltime(start)) < timeout
      sleep 10m
    endwhile
    if job_status(job) ==# 'run'
      call job_stop(job, 'kill')
      return 'Ferret bridge cleanup timed out'
    endif
    return get(job_info(job), 'exitval', -1) == 0 ? '' : 'Ferret bridge cleanup failed: ' . s:diagnostic
  catch
    return 'Ferret bridge cleanup failed: ' . v:exception
  finally
    let s:job = v:null
  endtry
endfunction

function! ferret#rpc#running() abort
  return has('job') && type(s:job) == v:t_job && job_status(s:job) ==# 'run'
endfunction

function! ferret#rpc#pid() abort
  return ferret#rpc#running() ? get(job_info(s:job), 'process', 0) : 0
endfunction
