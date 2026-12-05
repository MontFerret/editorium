if exists('g:loaded_ferret_runtime')
  finish
endif
let g:loaded_ferret_runtime = 1

command! -bang FerretRun call ferret#runtime#run(<bang>0)
command! FerretCancel call ferret#runtime#cancel()
command! -bang -nargs=? -complete=customlist,ferret#runtime#complete FerretRuntimes
      \ call ferret#runtime#runtimes(<bang>0, <q-args>)
command! FerretReload call ferret#runtime#reload()
command! FerretOutput call ferret#runtime#output()

nnoremap <silent> <Plug>(FerretRun) <Cmd>FerretRun<CR>
nnoremap <silent> <Plug>(FerretCancel) <Cmd>FerretCancel<CR>
nnoremap <silent> <Plug>(FerretOutput) <Cmd>FerretOutput<CR>

augroup ferret_runtime
  autocmd!
  autocmd BufDelete,BufWipeout * if exists('*ferret#runtime#close_buffer') | call ferret#runtime#close_buffer(str2nr(expand('<abuf>'))) | endif
  autocmd VimLeavePre * if exists('*ferret#runtime#shutdown') | call ferret#runtime#shutdown() | endif
augroup END

command! FerretDiagnostics call ferret#language#action('diagnostics')
command! FerretInfo call ferret#language#action('hover')
command! FerretSignature call ferret#language#action('signatureHelp')
command! FerretDefinition call ferret#language#action('definition')
command! FerretSymbols call ferret#language#action('documentSymbol')
command! FerretFormat call ferret#language#action('formatting')
command! FerretLanguageRestart call ferret#language#restart()

augroup ferret_language
  autocmd!
  autocmd FileType ferret call ferret#language#track(bufnr())
  autocmd BufWinEnter,BufWritePost,BufFilePost,TextChanged,TextChangedI,InsertLeave *
        \ if &l:filetype ==# 'ferret' | call ferret#language#track(bufnr()) | endif
  autocmd OptionSet endofline if &l:filetype ==# 'ferret' | call ferret#language#track(bufnr()) | endif
  autocmd InsertEnter,InsertLeave * if exists('*ferret#language#insert') | call ferret#language#insert() | endif
  autocmd BufUnload,BufDelete,BufWipeout,BufFilePre *
        \ if exists('*ferret#language#detach') | call ferret#language#detach(str2nr(expand('<abuf>'))) | endif
  autocmd ColorScheme * if exists('*ferret#presentation#colors') | call ferret#presentation#colors() | endif
  autocmd VimLeavePre * if exists('*ferret#language#stop') | call ferret#language#stop() | endif
augroup END

command! -bang FerretDebug call ferret#debug#launch(<bang>0)
command! FerretContinue call ferret#debug#control('continue')
command! FerretPause call ferret#debug#control('pause')
command! FerretStepInto call ferret#debug#control('stepIn')
command! FerretStepOver call ferret#debug#control('next')
command! FerretStepOut call ferret#debug#control('stepOut')
command! FerretStop call ferret#debug#control('stop')
command! FerretBreakpoint call ferret#breakpoint#toggle()
command! FerretClearBreakpoints call ferret#breakpoint#clear()
command! FerretBreakpoints call ferret#breakpoint#list()
command! FerretStack call ferret#debug#view('stack')
command! FerretVariables call ferret#debug#view('variables')
command! FerretWatches call ferret#debug#view('watches')
command! -nargs=+ FerretWatch call ferret#debug#watch(<q-args>)
command! -nargs=+ FerretEvaluate call ferret#debug#evaluate(<q-args>)

for s:command in ['Debug', 'Continue', 'Pause', 'StepOver', 'StepInto', 'StepOut', 'Stop', 'Breakpoint', 'Stack', 'Variables', 'Watches']
  execute 'nnoremap <silent> <Plug>(Ferret' . s:command . ') <Cmd>Ferret' . s:command . '<CR>'
endfor
unlet s:command

augroup ferret_debug
  autocmd!
  autocmd BufReadPost,BufFilePost *.fql if exists('*sign_place') | call ferret#breakpoint#restore(str2nr(expand('<abuf>'))) | endif
  autocmd BufWritePost,BufUnload *.fql if exists('*ferret#breakpoint#capture') | call ferret#breakpoint#capture(str2nr(expand('<abuf>'))) | endif
  autocmd TextChanged,TextChangedI,BufWritePost *.fql if exists('*ferret#debug#changed') | call ferret#debug#changed(bufnr()) | endif
  autocmd BufDelete,BufWipeout * if exists('*ferret#debug#close_source') | call ferret#debug#close_source(str2nr(expand('<abuf>'))) | endif
  autocmd BufWinLeave * if exists('b:ferret_debug_view') | call ferret#debug#dismiss(bufnr()) | endif
  autocmd ColorScheme * if exists('*ferret#breakpoint#colors') | call ferret#breakpoint#colors() | endif
augroup END
