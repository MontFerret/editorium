let s:checks = []
call writefile(['RETURN true'], 'installed.fql')
edit installed.fql
let s:source = bufnr()
call assert_equal('ferret', &l:filetype)
call assert_equal('// %s', &l:commentstring)
call assert_equal('ferretKeyword', synIDattr(synID(1, 1, 1), 'name'))
call assert_equal(1, len(globpath(&runtimepath, 'ftdetect/ferret.vim', 0, 1)))
call assert_equal(2, exists(':FerretRun'))
call assert_equal(2, exists(':FerretDebug'))
call assert_equal(2, exists(':FerretInfo'))
call assert_false(ferret#rpc#running())
help ferret
call assert_equal('ferret.txt', expand('%:t'))
close
call add(s:checks, 'static')

if !empty($EDITORIUM_VIM_INSTALLED_TARGET)
  execute 'source ' . fnameescape(expand('<sfile>:p:h') . '/runtime_helpers.vim')
  execute 'source ' . fnameescape(expand('<sfile>:p:h') . '/language_driver.vim')
  try
    let s:config = getcwd() . '/installed runtimes.json'
    call writefile([json_encode({'defaultRuntime': 'local', 'runtimes': [
          \ {'name': 'App', 'provider': 'wire', 'endpoint': $EDITORIUM_VIM_WIRE_ENDPOINT, 'insecure': v:true}]})], s:config)
    let g:ferret = {'runtime_config': s:config}
    call writefile(['return )'], 'installed language %.fql')
    execute 'edit ' . fnameescape('installed language %.fql')
    let s:language = bufnr()
    let s:diagnostics = FerretVimLanguage('diagnostics', {}, s:language).diagnostics
    call assert_equal(1, len(s:diagnostics))
    call assert_true(ferret#lsp#status().pid > 0)
    call setline(1, 'return math::ab')
    doautocmd TextChanged
    call FerretVimLanguage('completion.accept', {'position': {'line': 0, 'column': 15}, 'label': 'math::abs'}, s:language)
    call assert_equal('return math::abs', getline(1))
    call setline(1, 'return math::abs(-1)')
    doautocmd TextChanged
    call assert_equal([], FerretVimLanguage('diagnostics', {}, s:language).diagnostics)
    let s:hover = FerretVimLanguage('hover', {'position': {'line': 0, 'column': 13}}, s:language).hover
    call assert_match('math::abs(number:', s:hover)
    call assert_equal(['return )'], readfile('installed language %.fql'))
    bwipeout!
    if empty(v:errors)
      call add(s:checks, 'language')
    endif
    execute 'buffer ' . s:source
    let s:local = FerretVimTestTerminal(ferret#runtime#start(0, {}))
    call assert_equal('completed', s:local.outcome, string(s:local))
    if s:local.outcome ==# 'completed'
      call assert_equal('true', s:local.result)
      call add(s:checks, 'local-run')
    endif
    execute 'source ' . fnameescape(expand('<sfile>:p:h') . '/debug_native.vim')
    call writefile(['RETURN 3'], 'startup debug.fql')
    edit startup\ debug.fql
    let b:ferret_run = {'runtime':'App'}
    let s:starting = ferret#debug#session(ferret#debug#launch(0))
    call FerretVimDebugWait({-> filereadable($EDITORIUM_VIM_WIRE_MARKER . '.compile') || !empty(s:starting.terminal)}, 'held Wire compile')
    call assert_true(filereadable($EDITORIUM_VIM_WIRE_MARKER . '.compile'))
    FerretStop
    call FerretVimDebugWait({-> s:starting.state ==# 'terminating'}, 'accepted startup stop')
    call writefile([], $EDITORIUM_VIM_WIRE_MARKER . '.stop')
    call FerretVimDebugWait({-> !empty(s:starting.terminal)}, 'cancel held debug launch')
    call assert_equal('cancelled',s:starting.state,string(s:starting.terminal))
    call assert_true(s:starting.terminal.shutdownRequested && !s:starting.terminal.forced)
    call assert_equal(0,s:starting.terminal.code)
    if empty(v:errors) | call add(s:checks,'debug-startup-cancel') | endif
    call writefile(['RETURN DEMO::BLOCK(@token)'], 'installed wire.fql')
    edit installed\ wire.fql
    let s:run = ferret#runtime#start(0, {'runtime': 'App', 'parameters': {'token': 'installed'}})
    call FerretVimTestWait(s:run, {record -> filereadable($EDITORIUM_VIM_WIRE_MARKER) || !empty(record.terminal)})
    call assert_true(filereadable($EDITORIUM_VIM_WIRE_MARKER), 'Wire run did not enter the independent application')
    FerretCancel
    let s:wire = FerretVimTestTerminal(s:run)
    call assert_equal('cancelled', s:wire.outcome, string(s:wire))
    if s:wire.outcome ==# 'cancelled'
      call add(s:checks, 'wire-cancel')
    endif
    call FerretVimDebugSmoke('local')
    if empty(v:errors) | call add(s:checks,'local-debug') | endif
    call FerretVimDebugSmoke('App')
    call FerretVimDebugSiblings('App')
    if empty(v:errors) | call add(s:checks,'wire-debug') | endif
    call writefile(['RETURN )'], 'invalid debug.fql')
    edit invalid\ debug.fql
    let b:ferret_run = {'runtime':'App'}
    let s:failed = ferret#debug#session(ferret#debug#launch(0))
    call FerretVimDebugWait({-> !empty(s:failed.terminal)},'installed failed launch')
    call assert_equal('failed',s:failed.state)
    call assert_true(s:failed.pid>0 && !s:failed.terminal.forced)
    call assert_match('launch',s:failed.terminal.diagnostic)
    if empty(v:errors) | call add(s:checks,'failed-debug') | endif
  catch
    call add(v:errors, v:exception . ' at ' . v:throwpoint)
  finally
    call ferret#language#stop()
    call assert_equal(0, ferret#lsp#status().pid)
    if ferret#lsp#status().pid == 0
      call add(s:checks, 'language-cleanup')
    endif
    let s:cleanup = ferret#runtime#shutdown()
    call assert_equal('', s:cleanup)
    call assert_false(ferret#rpc#running())
    if empty(s:cleanup) && !ferret#rpc#running()
      call add(s:checks, 'cleanup')
    endif
  endtry
else
  call assert_equal(0, ferret#lsp#status().pid)
  call assert_equal('', &l:omnifunc)
endif

call writefile([json_encode({'version': v:versionlong, 'errors': v:errors, 'checks': s:checks})], $EDITORIUM_VIM_OUTPUT)
if !empty(v:errors)
  cquit
endif
qa!
