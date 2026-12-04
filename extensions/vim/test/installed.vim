let s:checks = []
call writefile(['RETURN true'], 'installed.fql')
edit installed.fql
let s:source = bufnr()
call assert_equal('ferret', &l:filetype)
call assert_equal('// %s', &l:commentstring)
call assert_equal('ferretKeyword', synIDattr(synID(1, 1, 1), 'name'))
call assert_equal(1, len(globpath(&runtimepath, 'ftdetect/ferret.vim', 0, 1)))
call assert_equal(2, exists(':FerretRun'))
call assert_false(ferret#rpc#running())
help ferret
call assert_equal('ferret.txt', expand('%:t'))
close
call add(s:checks, 'static')

if !empty($EDITORIUM_VIM_INSTALLED_TARGET)
  execute 'source ' . fnameescape(expand('<sfile>:p:h') . '/runtime_helpers.vim')
  try
    let s:config = getcwd() . '/installed runtimes.json'
    call writefile([json_encode({'defaultRuntime': 'local', 'runtimes': [
          \ {'name': 'App', 'provider': 'wire', 'endpoint': $EDITORIUM_VIM_WIRE_ENDPOINT, 'insecure': v:true}]})], s:config)
    let g:ferret = {'runtime_config': s:config}
    execute 'buffer ' . s:source
    let s:local = FerretVimTestTerminal(ferret#runtime#start(0, {}))
    call assert_equal('completed', s:local.outcome, string(s:local))
    if s:local.outcome ==# 'completed'
      call assert_equal('true', s:local.result)
      call add(s:checks, 'local-run')
    endif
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
  catch
    call add(v:errors, v:exception . ' at ' . v:throwpoint)
  finally
    let s:cleanup = ferret#runtime#shutdown()
    call assert_equal('', s:cleanup)
    call assert_false(ferret#rpc#running())
    if empty(s:cleanup) && !ferret#rpc#running()
      call add(s:checks, 'cleanup')
    endif
  endtry
endif

call writefile([json_encode({'version': v:versionlong, 'errors': v:errors, 'checks': s:checks})], $EDITORIUM_VIM_OUTPUT)
if !empty(v:errors)
  cquit
endif
qa!
