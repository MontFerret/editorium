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
