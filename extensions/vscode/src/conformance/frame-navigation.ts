import * as vscode from 'vscode';

export function frameDestinationMatches(document: vscode.Uri, line: number, target: string, targetLine: number) {
  return document.scheme === 'file' && document.fsPath === vscode.Uri.file(target).fsPath && line === targetLine;
}
