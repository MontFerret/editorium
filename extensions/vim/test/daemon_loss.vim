runtime plugin/ferret.vim
execute 'source ' . fnameescape(expand('<sfile>:p:h') . '/runtime_helpers.vim')
let g:ferret = {'bridge_path': $EDITORIUM_VIM_BUILT, 'daemon_path': $EDITORIUM_VIM_DAEMON}

function! s:ProcessReply(processes, error) abort
  if !empty(a:error)
    throw a:error
  endif
  let alive = filter(copy(a:processes), {_, process -> process.Alive})
  call assert_equal(1, len(alive))
  call writefile([string(alive[0].PID)], 'daemon.pid')
endfunction

call writefile(['WAIT(60s)', 'RETURN true'], 'held.fql')
edit held.fql
let run = ferret#runtime#start(0, {})
call FerretVimTestWait(run, {record -> get(record, 'admitted', 0)})
call ferret#runtime#processes(function('s:ProcessReply'))
let result = FerretVimTestTerminal(run)
call assert_equal('daemon-terminated', result.kind, string(result))
call writefile(['RETURN 91'], 'recovery.fql')
edit recovery.fql
let result = FerretVimTestTerminal(ferret#runtime#start(0, {}))
call assert_equal('completed', result.outcome, string(result))
call assert_equal('91', result.result)
call assert_equal('', ferret#runtime#shutdown())
for error in v:errors
  echomsg error
endfor
if !empty(v:errors)
  cquit
endif
qa!
