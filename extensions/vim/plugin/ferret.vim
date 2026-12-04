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
