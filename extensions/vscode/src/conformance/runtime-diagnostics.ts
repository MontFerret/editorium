import { AsyncLocalStorage } from 'node:async_hooks';
import * as vscode from 'vscode';

interface DiagnosticScope {
  open: boolean;
  messages: string[];
}

/** Observe native message calls from the action that produced them in the test host. */
export class RuntimeDiagnostics implements vscode.Disposable {
  private readonly scopes = new AsyncLocalStorage<DiagnosticScope>();
  private readonly showError = vscode.window.showErrorMessage;
  private readonly showWarning = vscode.window.showWarningMessage;
  private probe?: { name: string; scope: DiagnosticScope };

  constructor() {
    vscode.window.showErrorMessage = this.observe(this.showError);
    vscode.window.showWarningMessage = this.observe(this.showWarning);
  }

  async activate<T>(activate: () => Thenable<T>): Promise<T> {
    const register = vscode.debug.registerDebugConfigurationProvider;
    let observed = false;
    vscode.debug.registerDebugConfigurationProvider = (type, provider, trigger) => {
      if (type !== 'ferret') return register.call(vscode.debug, type, provider, trigger);
      observed = true;
      return register.call(vscode.debug, type, {
        provideDebugConfigurations: provider.provideDebugConfigurations?.bind(provider),
        resolveDebugConfiguration: this.resolve(provider, provider.resolveDebugConfiguration),
        resolveDebugConfigurationWithSubstitutedVariables: this.resolve(
          provider, provider.resolveDebugConfigurationWithSubstitutedVariables,
        ),
      }, trigger);
    };
    try {
      const result = await activate();
      if (!observed) throw new Error('Ferret Debug configuration provider was not registered during activation');
      return result;
    } finally {
      vscode.debug.registerDebugConfigurationProvider = register;
    }
  }

  async command<T>(run: () => Thenable<T>) {
    const scope: DiagnosticScope = { open: true, messages: [] };
    try {
      const result = await this.scopes.run(scope, run);
      return { result, messages: scope.messages };
    } finally {
      scope.open = false;
    }
  }

  async debug<T>(name: string, start: () => Thenable<T>) {
    if (this.probe) throw new Error(`Debug probe ${this.probe.name} is still active`);
    const scope: DiagnosticScope = { open: true, messages: [] };
    this.probe = { name, scope };
    try {
      const result = await start();
      return { result, messages: scope.messages };
    } finally {
      scope.open = false;
      this.probe = undefined;
    }
  }

  dispose(): void {
    vscode.window.showErrorMessage = this.showError;
    vscode.window.showWarningMessage = this.showWarning;
    this.scopes.disable();
  }

  private resolve(
    provider: vscode.DebugConfigurationProvider,
    resolve: vscode.DebugConfigurationProvider['resolveDebugConfiguration'],
  ): vscode.DebugConfigurationProvider['resolveDebugConfiguration'] {
    if (!resolve) return undefined;
    return (folder, config, token) => {
      const probe = this.probe;
      // The provider call returns from the workbench over RPC in a separate async context.
      if (probe && probe.name === config.name) {
        return this.scopes.run(probe.scope, () => resolve.call(provider, folder, config, token));
      }
      return resolve.call(provider, folder, config, token);
    };
  }

  private observe(show: typeof vscode.window.showErrorMessage): typeof show {
    return new Proxy(show, {
      apply: (target, receiver, args) => {
        const scope = this.scopes.getStore();
        if (scope?.open) scope.messages.push(args[0]);
        return Reflect.apply(target, receiver, args);
      },
    });
  }
}
