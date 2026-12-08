// node_version_check.d.mts gives the plain-JavaScript version check its type, so `tsc --noEmit` can check callers.

// isSupportedNodeVersion is true for Node 22.18.0 and later; anything it cannot read is false.
export declare function isSupportedNodeVersion(version: string): boolean;
