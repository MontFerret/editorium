function! FerretVimDebugWait(Predicate, context) abort
  let start = reltime()
  while !a:Predicate()
    if reltimefloat(reltime(start)) > 12 | throw 'Timed out: ' . a:context | endif
    sleep 5m
  endwhile
endfunction

function! FerretVimDebugSmoke(runtime) abort
  call writefile(['LET items = [{value: 41}]', 'RETURN items[0].value + 1'], 'debug smoke.fql')
  edit debug\ smoke.fql
  let source = bufnr()
  let b:ferret_run = {'runtime': a:runtime}
  call cursor(2,1)
  FerretBreakpoint
  let id = ferret#debug#launch(0)
  let r = ferret#debug#session(id)
  call FerretVimDebugWait({-> !empty(r.stop) || !empty(r.terminal)}, 'debug breakpoint ' . a:runtime)
  call assert_equal('suspended',r.state,string(r.terminal))
  if empty(r.stop) | throw string(r.terminal) | endif
  call assert_equal(2, get(r.stack[0], 'line', 0))
  call assert_equal('FerretBreakpointVerified', sign_getplaced(source,{'group':'FerretBreakpoints'})[0].signs[0].name)
  FerretEvaluate items[0].value
  call FerretVimDebugWait({-> !empty(filter(getline(1,'$'),{_,v -> v =~# '= 41$'}))}, 'frame evaluation')
  close
  FerretContinue
  call FerretVimDebugWait({-> !empty(r.terminal)}, 'debug completion')
  call assert_equal('completed',r.state,string(r.terminal))
  call assert_equal(0,r.terminal.code)
  call assert_false(r.terminal.forced)
  call assert_match('42',join(r.output))
  call assert_equal([],sign_getplaced(source,{'group':'FerretDebug' . id})[0].signs)
  FerretClearBreakpoints
endfunction

function! s:DebugAdmission() abort
  call writefile(['RETURN 1'], 'debug admission.fql')
  edit debug\ admission.fql
  call setline(1,'RETURN 2')
  try
    FerretDebug
    call assert_report('modified buffer admitted')
  catch
    call assert_match('FerretDebug!',v:exception)
  endtry
  setlocal readonly
  try
    FerretDebug!
    call assert_report('readonly write admitted')
  catch
    call assert_match('Could not save',v:exception)
  endtry
  call assert_equal(['RETURN 1'],readfile('debug admission.fql'))
  setlocal noreadonly
  let r=ferret#debug#session(ferret#debug#launch(1))
  call FerretVimDebugWait({-> !empty(r.terminal)}, 'save and debug')
  call assert_equal('completed',r.state,string(r.terminal))
  call assert_equal(['RETURN 2'],readfile('debug admission.fql'))
  call mkdir('real-debug-root')
  call writefile(['LET n = 40', 'RETURN n + 2'], 'real-debug-root/main.fql')
  if has('win32')
    let target = fnamemodify('real-debug-root/main.fql', ':p:h')
    call system('cmd /c mklink /J linked-debug-root ' . shellescape(target))
  else
    call system('ln -s real-debug-root linked-debug-root')
  endif
  call assert_equal(0,v:shell_error,'create linked workspace')
  let previous = copy(g:ferret)
  try
    let g:ferret.workspace_root = fnamemodify('linked-debug-root', ':p')
    edit linked-debug-root/main.fql
    let original = bufnr()
    call cursor(2, 1)
    FerretBreakpoint
    call cursor(1, 1)
    let linked = ferret#debug#session(ferret#debug#launch(0))
    call FerretVimDebugWait({-> !empty(linked.stop) || !empty(linked.terminal)}, 'breakpoint through linked workspace')
    if empty(linked.stop) | throw 'Linked workspace did not stop: ' . string(linked.terminal) | endif
    call assert_equal([original,2], [bufnr(),line('.')], 'navigate in original linked source buffer')
    let signs = sign_getplaced(original,{'group':'FerretBreakpoints'})[0].signs
    call assert_equal(['FerretBreakpointVerified'], map(signs,{_,v -> v.name}), string(linked.bindings))
    FerretContinue
    call FerretVimDebugWait({-> !empty(linked.terminal)}, 'debug through linked workspace')
    FerretClearBreakpoints
    call assert_equal('completed',linked.state,string(linked.terminal))
    call assert_match('42',join(linked.output))
  finally
    let g:ferret = previous
  endtry
endfunction

function! FerretVimDebugCases() abort
  return [['DebugAdmission',function('s:DebugAdmission')],['DebugInspection',function('FerretVimDebugSmoke',['local'])],
        \ ['DebugSiblings',function('FerretVimDebugSiblings',['local'])], ['DebugPauseAndPresentation',function('s:DebugPauseAndPresentation')]]
endfunction

function! FerretVimDebugSiblings(runtime) abort
  let sessions=[]
  for name in ['first', 'second']
    call writefile(['LET marker = "' . name . '"','RETURN marker'], 'debug-' . name . '.fql')
    execute 'edit debug-' . name . '.fql'
    call cursor(2,1)
    let b:ferret_run={'runtime':a:runtime}
    FerretBreakpoint
    let r=ferret#debug#session(ferret#debug#launch(0))
    call FerretVimDebugWait({-> !empty(r.stop) || !empty(r.terminal)}, 'independent debugger ' . name)
    call assert_equal('suspended',r.state,string(r.terminal))
    call add(sessions,r)
  endfor
  FerretStop
  call FerretVimDebugWait({-> !empty(sessions[1].terminal)},'stop second debugger')
  call assert_equal('cancelled',sessions[1].state)
  call assert_notequal(sessions[0].pid,sessions[1].pid)
  execute 'buffer ' . sessions[0].source
  FerretEvaluate marker
  call FerretVimDebugWait({-> !empty(filter(getline(1,'$'),{_,v -> v =~# '= "first"$'}))},'surviving session')
  close
  FerretContinue
  call FerretVimDebugWait({-> !empty(sessions[0].terminal)},'finish first debugger')
  call assert_equal('completed',sessions[0].state)
  FerretClearBreakpoints
endfunction

function! s:DebugPauseAndPresentation() abort
  call writefile(['RETURN FOR i IN 1..1000000', ' LET delay = WAIT(10)', ' LET value = i + 1', ' RETURN value'], 'pause.fql')
  edit pause.fql
  let source = bufnr()
  call sign_define('FerretTestOther', {'text': '*'})
  call sign_place(1, 'OtherPlugin', 'FerretTestOther', source, {'lnum': 3})
  call cursor(3, 1)
  FerretBreakpoint
  let r = ferret#debug#session(ferret#debug#launch(0))
  call FerretVimDebugWait({-> !empty(r.stop)}, 'first loop breakpoint')
  call assert_equal(3, line('.'))
  let duplicate = ferret#debug#session(ferret#debug#launch(0))
  call FerretVimDebugWait({-> !empty(duplicate.terminal)}, 'duplicate source rejected')
  call assert_match('active debug session',duplicate.terminal.diagnostic)
  call assert_equal(0,duplicate.pid)
  call assert_equal([], FerretVimLanguage('diagnostics', {}, source).diagnostics)
  FerretWatch i
  call FerretVimDebugWait({-> !empty(filter(getline(1,'$'),{_,v -> v =~# '= 1$'}))}, 'loop watch')
  call assert_equal('nofile', &buftype)
  call assert_false(&modified)
  close
  FerretClearBreakpoints
  call FerretVimDebugWait({-> empty(get(r.bindings,r.path,{'pending':1}))}, 'clear before resume')
  FerretContinue
  FerretStepOver
  call FerretVimDebugWait({-> r.state ==# 'running'}, 'confirmed resume')
  FerretPause
  call FerretVimDebugWait({-> get(r.stop,'reason','') ==# 'pause'}, 'pause running loop')
  call assert_false(has_key(r.views, 'watches'))
  call assert_equal(1, len(sign_getplaced(source, {'group':'OtherPlugin'})[0].signs))
  call setline(3,' LET value = i + 2')
  doautocmd TextChanged
  call assert_true(r.mismatch)
  call assert_equal([], sign_getplaced(source, {'group':'FerretDebug' . r.id})[0].signs)
  FerretStop
  call FerretVimDebugWait({-> !empty(r.terminal)}, 'stop paused loop')
  call assert_equal('cancelled',r.state,string(r.terminal))
  call assert_true(&modified)
  call assert_equal(' LET value = i + 1',readfile('pause.fql')[2])
  let b:ferret_debug = {'stop_on_entry':1}
  let next = ferret#debug#session(ferret#debug#launch(1))
  call FerretVimDebugWait({-> !empty(next.stop)}, 'fresh adapter')
  call assert_notequal(r.pid,next.pid)
  FerretWatches
  call assert_equal('i',next.trees.watches[0].expression)
  close
  FerretStop
  call FerretVimDebugWait({-> !empty(next.terminal)}, 'finish fresh adapter')
  call sign_unplace('OtherPlugin')
endfunction
