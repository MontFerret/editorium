let s:sessions = {}
let s:latest = {}
let s:watches = v:null

function! s:Watches() abort
  if s:watches is v:null | let s:watches = json_decode(get(g:, 'FERRET_WATCHES', '{}')) | endif
  return s:watches
endfunction

function! ferret#debug#session(id) abort
  return get(s:sessions, a:id, {})
endfunction

function! s:Current() abort
  let id = get(b:, 'ferret_debug_id', get(s:latest, bufnr(), 0))
  if has_key(s:sessions, id) | return s:sessions[id] | endif
  if &l:filetype ==# 'ferret' || exists('b:ferret_output_source')
    throw 'Choose the Ferret source or debugger view for a session'
  endif
  let live = filter(values(s:sessions), {_, r -> empty(r.terminal)})
  if len(live) != 1 | throw 'Choose the Ferret source or debugger view for a session' | endif
  return live[0]
endfunction

function! ferret#debug#report(result, error) abort
  if !empty(a:error) && a:error !~# 'inspection expired'
    echohl ErrorMsg | echomsg 'Ferret: ' . a:error | echohl None
  endif
endfunction

function! ferret#debug#send(r, action, args, Callback) abort
  let params = extend({'session': a:r.id, 'generation': a:r.generation, 'frame': a:r.frame, 'action': a:action}, copy(a:args))
  let id = ferret#rpc#next()
  call ferret#rpc#send(a:r.bridge, id, 'debug.command', params, a:Callback)
  return id
endfunction

function! ferret#debug#check_snapshot(path) abort
  let disk = join(readfile(a:path, 'b'), "\n")
  if &l:fileformat ==# 'dos'
    let disk = substitute(disk, '\%#=1\Z\r\n', "\n", 'g')
  elseif &l:fileformat ==# 'mac'
    let disk = substitute(disk, '\%#=1\Z\r', "\n", 'g')
  endif
  if &l:bomb && strpart(disk,0,3) ==# "\xef\xbb\xbf" | let disk = strpart(disk,3) | endif
  if !empty(&l:fileencoding) && &l:fileencoding !=# &encoding
    let disk = iconv(disk, &l:fileencoding, &encoding)
  endif
  if disk !=# ferret#text#source(bufnr())
    throw 'Saved source differs from this buffer. Inspect the disk change, then reload or save before debugging.'
  endif
endfunction

function! ferret#debug#launch(save) abort
  if !exists('*sign_place') | throw 'Ferret Debug requires Vim with +signs' | endif
  let [bridge, params] = ferret#runtime#launch_input(a:save, {}, 'Debug')
  call ferret#breakpoint#capture(bufnr())
  let params.breakpoints = ferret#breakpoint#definitions()
  let params.stopOnEntry = get(get(b:, 'ferret_debug', {}), 'stop_on_entry', 0) ? v:true : v:false
  let id = ferret#rpc#next()
  let source = bufnr()
  let path = ferret#breakpoint#path(params.path)
  let r = {'id': id, 'source': source, 'path': path, 'root': '', 'bridge': bridge,
        \ 'digest': sha256(ferret#text#source(source)), 'tick': b:changedtick, 'window': win_getid(), 'state': 'starting', 'generation': 0, 'frame': 0,
        \ 'stack': [], 'bindings': {}, 'views': {}, 'output': [], 'terminal': {}, 'runtime': '', 'provider': '',
        \ 'trees': {}, 'pid': 0, 'stop': {}, 'mismatch': 0}
  call ferret#runtime#submit(bridge, params, 'debug.launch', id, function('s:LaunchReply', [r]))
  for old in values(s:sessions)
    if !empty(old.terminal) && empty(old.views) && (old.source == source || !bufexists(old.source))
      call remove(s:sessions, old.id)
    endif
  endfor
  let s:sessions[id] = r
  let s:latest[source] = id
  return id
endfunction

function! s:LaunchReply(r, result, error) abort
  if !empty(a:error) | call s:End(a:r, {'state': 'failed', 'diagnostic': a:error}) | endif
endfunction

function! ferret#debug#control(action) abort
  let r = s:Current()
  if !empty(r.terminal) | throw 'Debug session has ended. Start another with :FerretDebug' | endif
  call ferret#debug#send(r, a:action, {}, function('ferret#debug#report'))
endfunction

function! ferret#debug#breakpoints(path) abort
  let lines = get(ferret#breakpoint#definitions(), a:path, [])
  for r in values(s:sessions)
    if empty(r.terminal) && !(r.path ==# a:path && r.mismatch)
      call ferret#debug#send(r, 'breakpoints', {'path': a:path, 'lines': lines}, function('ferret#debug#report'))
    endif
  endfor
endfunction

function! s:Invalidate(r) abort
  let a:r.frame = 0
  let a:r.stack = []
  let a:r.stop = {}
  let a:r.trees = {}
  call sign_unplace('FerretDebug' . a:r.id)
endfunction

function! s:End(r, terminal) abort
  call s:Invalidate(a:r)
  let a:r.terminal = a:terminal
  let a:r.state = a:terminal.state
  let a:r.bindings = {}
  if get(s:latest, a:r.source, 0) == a:r.id
    let remaining = filter(values(s:sessions), {_, other -> other.source == a:r.source && empty(other.terminal)})
    if !empty(remaining)
      let active = sort(remaining, {left,right -> right.id-left.id})[0]
      let s:latest[a:r.source] = active.id
      call ferret#breakpoint#confirm(active.path, active.mismatch ? {} : get(active.bindings, active.path, {}))
    else
      call ferret#breakpoint#confirm(a:r.path, {})
    endif
  endif
  call ferret#debug#render(a:r)
  echohl ModeMsg | echomsg 'Ferret Debug ' . a:r.state . ': ' . get(a:terminal, 'diagnostic', '') | echohl None
endfunction

function! ferret#debug#event(packet) abort
  let r = ferret#debug#session(a:packet.run)
  if empty(r) || !empty(r.terminal) | return | endif
  let data = get(a:packet, 'result', {})
  let event = a:packet.event
  if event ==# 'debug.state'
    call s:Invalidate(r)
    let r.state = data.state
    if data.state ==# 'running' || data.state ==# 'suspended' | let r.launched = 1 | endif
    let r.generation = data.generation
    let r.root = ferret#breakpoint#path(data.workspace)
    let r.program = ferret#breakpoint#path(data.program)
    let r.runtime = data.runtime
    let r.provider = data.provider
  elseif event ==# 'debug.adapter'
    let r.pid = data.PID
  elseif event ==# 'debug.bindings'
    let bound = {}
    for i in range(len(data.requested))
      let bound[data.requested[i]] = data.bindings[i]
    endfor
    let r.bindings[data.path] = bound
    if data.path ==# r.path && get(s:latest,r.source,0) == r.id
      call ferret#breakpoint#confirm(data.path, r.mismatch ? {} : bound)
    endif
  elseif event ==# 'debug.stopped'
    if data.generation != r.generation | return | endif
    let r.stack = data.stack.stackFrames
    let r.total = get(data.stack, 'totalFrames', len(r.stack))
    let r.stack_start = 0
    let r.frame = data.frame
    let r.stop = data
    call s:Navigate(r, r.stack[0], 1)
    call s:Refresh(r)
  elseif event ==# 'debug.output'
    call extend(r.output, split(data.text, "\n"))
    let bytes = 0
    for i in reverse(range(len(r.output)))
      let bytes += strlen(r.output[i]) + 1
      if bytes > 262144 || len(r.output)-i>200
        call remove(r.output,0,i)
        call insert(r.output,'[Earlier debug output truncated]')
        break
      endif
    endfor
  elseif event ==# 'debug.terminal'
    call s:End(r, data)
    return
  endif
  call ferret#debug#render(r)
endfunction

function! s:Navigate(r, frame, mark) abort
  let path = get(get(a:frame, 'source', {}), 'path', '')
  if empty(path) || !filereadable(path)
    let a:r.notice = 'Source unavailable: ' . path | return
  endif
  let physical = ferret#breakpoint#path(path)
  let owner = has('win32') ? physical ==? a:r.program : physical ==# a:r.program
  let buffer = owner && bufexists(a:r.source) ? a:r.source : bufnr(path)
  if buffer < 0 | let buffer = bufadd(path) | endif
  call bufload(buffer)
  if a:r.mismatch || getbufvar(buffer, '&fileformat') ==# 'mac' || (getbufvar(buffer, '&modified') && sha256(ferret#text#source(buffer)) !=# a:r.digest)
    let a:r.notice = 'Source differs from the launch snapshot. Save and start a new Debug session.'
    return
  endif
  let row = a:frame.line
  let lines = getbufline(buffer, row)
  if empty(lines) | let a:r.notice = 'Source location unavailable' | return | endif
  " DAP counts UTF-16 units on physical LF-delimited lines.
  let units = 1
  let byte = 1
  for code in str2list(lines[0])
    if units >= a:frame.column | break | endif
    let units += code > 0xffff ? 2 : 1
    let byte += strlen(nr2char(code))
  endfor
  if units != a:frame.column | let a:r.notice = 'Invalid debugger source column' | return | endif
  if a:mark
    call sign_place(1, 'FerretDebug' . a:r.id, 'FerretDebugPosition', buffer, {'lnum': row, 'priority': 20})
  endif
  let win = bufwinid(buffer)
  if win < 0 && win_id2win(a:r.window) > 0 && !getbufvar(winbufnr(win_id2win(a:r.window)), '&modified')
    call win_execute(a:r.window, 'keepalt buffer ' . buffer)
    let win = a:r.window
  endif
  if win < 0 | let a:r.notice = 'Frame at ' . path . ':' . row | return | endif
  call win_execute(win, 'call cursor(' . row . ',' . byte . ')')
  let a:r.notice = ''
endfunction

function! ferret#debug#changed(buffer) abort
  for r in values(s:sessions)
    if r.source == a:buffer && empty(r.terminal) && getbufvar(a:buffer, 'changedtick') != r.tick
      let r.tick = getbufvar(a:buffer, 'changedtick')
      let was_changed = r.mismatch
      let r.mismatch = sha256(ferret#text#source(a:buffer)) !=# r.digest
      call ferret#breakpoint#capture(r.source)
      if was_changed && !r.mismatch
        call ferret#debug#breakpoints(r.path)
      endif
      if get(s:latest,r.source,0) == r.id
        call ferret#breakpoint#confirm(r.path, r.mismatch ? {} : get(r.bindings,r.path,{}))
      endif
      if r.mismatch
        let r.notice = 'Source changed since launch'
        call sign_unplace('FerretDebug' . r.id)
      elseif !empty(r.stop)
        call s:Navigate(r,r.stop.stack.stackFrames[0],1)
      endif
      call ferret#debug#render(r)
    endif
  endfor
endfunction

function! ferret#debug#close_source(buffer) abort
  for r in values(s:sessions)
    if r.source == a:buffer && empty(r.terminal)
      call ferret#debug#send(r, 'stop', {}, function('ferret#debug#report'))
    endif
  endfor
endfunction

function! ferret#debug#starting() abort
  return !empty(filter(values(s:sessions), {_, r -> r.state ==# 'starting' || (r.state ==# 'terminating' && !get(r,'launched',0))}))
endfunction

function! ferret#debug#disconnected(message) abort
  for r in values(s:sessions)
    if empty(r.terminal) | call s:End(r, {'state': 'failed', 'diagnostic': a:message}) | endif
  endfor
endfunction

function! s:Open(r, view) abort
  let buffer = get(a:r.views, a:view, 0)
  if buffer > 0 && bufwinid(buffer) > 0 | call win_gotoid(bufwinid(buffer)) | return | endif
  botright 12new
  setlocal buftype=nofile bufhidden=wipe noswapfile nobuflisted nowrap
  let b:ferret_debug_id = a:r.id
  let b:ferret_debug_view = a:view
  let a:r.views[a:view] = bufnr()
  nnoremap <silent><buffer> <CR> <Cmd>call ferret#debug#activate()<CR>
  nnoremap <silent><buffer> q <Cmd>close<CR>
  if a:view ==# 'watches'
    nnoremap <silent><buffer> d <Cmd>call ferret#debug#unwatch()<CR>
  endif
endfunction

function! ferret#debug#dismiss(buffer) abort
  let r = ferret#debug#session(getbufvar(a:buffer, 'ferret_debug_id', 0))
  let view = getbufvar(a:buffer, 'ferret_debug_view', '')
  if empty(r) || get(r.views, view, 0) != a:buffer | return | endif
  call remove(r.views, view)
  if has_key(r.trees, view) | call remove(r.trees, view) | endif
  if empty(r.terminal) && ferret#rpc#running()
    call ferret#debug#send(r, 'cancelView', {'view': view}, function('ferret#debug#report'))
  endif
endfunction

function! ferret#debug#view(view) abort
  let r = s:Current()
  call s:Open(r, a:view)
  if r.frame && !has_key(r.trees, a:view)
    if a:view ==# 'variables' | call ferret#tree#scopes(r) | endif
    if a:view ==# 'watches' | call s:WatchValues(r) | endif
  endif
  call ferret#debug#render(r)
endfunction

function! ferret#debug#output(run_id) abort
  if exists('b:ferret_output_source') || (a:run_id > 0 && !has_key(s:latest, bufnr()) && !exists('b:ferret_debug_id'))
    return 0
  endif
  try | let r = s:Current() | catch | return 0 | endtry
  if a:run_id > r.id && !exists('b:ferret_debug_id') | return 0 | endif
  call s:Open(r, 'output')
  call ferret#debug#render(r)
  return 1
endfunction

function! s:Refresh(r) abort
  if has_key(a:r.views, 'variables') | call ferret#tree#scopes(a:r) | endif
  call s:WatchValues(a:r)
endfunction

function! s:WatchValues(r) abort
  if has_key(a:r.trees, 'watches')
    call ferret#debug#send(a:r, 'cancelView', {'view':'watches'}, function('ferret#debug#report'))
  endif
  let a:r.trees.watches = []
  for expression in get(s:Watches(), a:r.root, [])
    call ferret#tree#evaluate(a:r, 'watches', expression)
  endfor
endfunction

function! ferret#debug#watch(expression) abort
  let r = s:Current()
  if empty(r.root) | throw 'Wait for the debugger to acquire the workspace' | endif
  let watches = s:Watches()
  if !has_key(watches, r.root) | let watches[r.root] = [] | endif
  if index(watches[r.root], a:expression)<0 | call add(watches[r.root], a:expression) | endif
  let g:FERRET_WATCHES = json_encode(watches)
  call s:Open(r, 'watches')
  if r.frame | call s:WatchValues(r) | endif
  call ferret#debug#render(r)
endfunction

function! ferret#debug#unwatch() abort
  if b:ferret_debug_view !=# 'watches' | return | endif
  let r = s:Current()
  let row = get(b:ferret_debug_rows, line('.')-1, {})
  if !has_key(row, 'expression') | return | endif
  let watches = s:Watches()
  call filter(watches[r.root], {_, expr -> expr !=# row.expression})
  let g:FERRET_WATCHES = json_encode(watches)
  if r.frame
    call s:WatchValues(r)
  endif
  call ferret#debug#render(r)
endfunction

function! ferret#debug#evaluate(expression) abort
  let r = s:Current()
  if !r.frame | throw 'Evaluate requires a suspended frame' | endif
  call s:Open(r, 'evaluate')
  if has_key(r.trees,'evaluate')
    call ferret#debug#send(r, 'cancelView', {'view':'evaluate'}, function('ferret#debug#report'))
  endif
  let r.trees.evaluate = []
  call ferret#tree#evaluate(r, 'evaluate', a:expression)
endfunction

function! ferret#debug#render(r) abort
  for [view, buf] in items(a:r.views)
    if !bufloaded(buf) | continue | endif
    let rows = [{'label': 'Ferret ' . view . ' | ' . a:r.state . ' | ' . a:r.runtime}]
    if !empty(get(a:r, 'notice', '')) | call add(rows, {'label': a:r.notice}) | endif
    if view ==# 'stack'
      if get(a:r, 'stack_start', 0)>0 | call add(rows, {'label': 'Previous frames', 'offset': a:r.stack_start-100}) | endif
      for frame in a:r.stack
        call add(rows, {'label': (frame.id==a:r.frame ? '> ' : '  ') . frame.name . '  ' . get(get(frame,'source',{}),'path','?') . ':' . frame.line, 'frame': frame})
      endfor
      if get(a:r, 'total', 0)>get(a:r, 'stack_start', 0)+len(a:r.stack) && a:r.frame
        call add(rows, {'label': 'More frames', 'offset': a:r.stack_start+100})
      endif
    elseif view ==# 'output'
      for text in a:r.output | call add(rows, {'label': text}) | endfor
      if !empty(get(a:r.terminal,'diagnostic','')) | call add(rows, {'label': a:r.terminal.diagnostic}) | endif
    elseif view ==# 'watches' && !a:r.frame
      for expr in get(s:Watches(),a:r.root,[])
        call add(rows, {'label':expr, 'expression':expr})
      endfor
    else
      call ferret#tree#flatten(rows, get(a:r.trees, view, []), 0)
    endif
    call setbufvar(buf, 'ferret_debug_rows', rows)
    call setbufvar(buf, '&modifiable', 1)
    call setbufline(buf, 1, map(copy(rows), {_, row -> substitute(row.label, '[\r\n]', ' ', 'g')}))
    if !empty(getbufline(buf,len(rows)+1)) | call deletebufline(buf,len(rows)+1,'$') | endif
    call setbufvar(buf, '&modifiable', 0)
    call setbufvar(buf, '&modified', 0)
  endfor
endfunction

function! ferret#debug#activate() abort
  let r = s:Current()
  let row = get(b:ferret_debug_rows, line('.')-1, {})
  if has_key(row, 'frame')
    call ferret#debug#send(r, 'selectFrame', {'target':row.frame.id}, function('s:Selected',[r,r.generation,row.frame]))
  elseif b:ferret_debug_view ==# 'stack' && has_key(row,'offset')
    call ferret#debug#send(r,'stackTrace',{'start':row.offset},function('s:Frames',[r,r.generation,row.offset]))
  elseif has_key(row, 'node')
    call ferret#tree#activate(r, b:ferret_debug_view, row)
  endif
endfunction

function! s:Frames(r, generation, offset, result, error) abort
  if !empty(a:error) | call ferret#debug#report({},a:error) | return | endif
  if a:r.generation!=a:generation || !a:r.frame | return | endif
  let a:r.stack = a:result.stackFrames
  let a:r.stack_start = a:offset
  call ferret#debug#render(a:r)
endfunction

function! s:Selected(r, generation, frame, result, error) abort
  if !empty(a:error) | call ferret#debug#report({},a:error) | return | endif
  if a:r.generation!=a:generation || a:r.state!=#'suspended' | return | endif
  let a:r.frame = a:result.frame
  let a:r.trees = {}
  call s:Navigate(a:r,a:frame,0)
  call s:Refresh(a:r)
  call ferret#debug#render(a:r)
endfunction
