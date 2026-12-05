runtime plugin/ferret.vim
execute 'source ' . fnameescape(expand('<sfile>:p:h') . '/runtime_helpers.vim')
execute 'source ' . fnameescape(expand('<sfile>:p:h') . '/language_driver.vim')
let g:ferret = {'bridge_path': $EDITORIUM_VIM_BUILT, 'daemon_endpoint': $EDITORIUM_VIM_EXTERNAL_ENDPOINT,
      \ 'daemon_token_env': 'EDITORIUM_VIM_EXTERNAL_TOKEN', 'workspace_root': $EDITORIUM_VIM_EXTERNAL_ROOT,
      \ 'language_server_path': $EDITORIUM_VIM_DAEMON}
edit vim.fql
let run = ferret#runtime#start(0, {})
if !empty($EDITORIUM_VIM_DAEMON)
  call FerretVimLanguage('diagnostics', {}, bufnr())
endif
if $EDITORIUM_VIM_EXTERNAL_MODE ==# 'registered'
  let record = FerretVimTestWait(run, {record -> get(record, 'admitted', 0) || !empty(record.terminal)})
  call assert_true(record.admitted, string(record.terminal))
  FerretCancel
  let result = FerretVimTestTerminal(run)
  call assert_equal('cancelled', result.outcome, string(result))
else
  let result = FerretVimTestTerminal(run)
  call assert_equal('failed', result.outcome)
  call assert_match('workspace .* is not registered', result.text)
endif
call assert_equal('', ferret#runtime#shutdown())
for error in v:errors
  echomsg error
endfor
if !empty(v:errors)
  cquit
endif
qa!
