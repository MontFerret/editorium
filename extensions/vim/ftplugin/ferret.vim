if exists('b:did_ftplugin')
  finish
endif
let b:did_ftplugin = 1

setlocal comments=s1:/*,mb:*,ex:*/,://
setlocal commentstring=//\ %s
let b:undo_ftplugin = 'setlocal comments< commentstring< | if exists("*ferret#language#detach") | call ferret#language#detach(bufnr()) | endif'
