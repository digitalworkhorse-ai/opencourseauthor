'use strict';
// Files in memory for the program, which expects a disk. Go calls these
// functions as in Node, see syscall/fs_js.go. fileWritten is called with every
// file the program has written completely. If it returns a promise for a renamed
// file, the program waits for it, and false takes the renaming back.
(function () {
  const files = new Map(); // path -> { data, size, changed }
  const folders = new Set(['/', '/tmp', '/settings', '/files']);
  const open = new Map();
  let next = 100;
  const saved = (path, node, from) => {
    node.changed = false;
    return globalThis.fileWritten?.(path, node.data.slice(0, node.size), from);
  };
  const failure = (code) => Object.assign(new Error(code), { code });
  const tidy = (path) => '/' + path.split('/').filter((part) => part && part !== '.').join('/');
  const answer = (done, task) => {
    let result;
    try { result = task(); } catch (error) { done(error); return; }
    done(null, result);
  };
  const stat = (node, folder) => ({
    isDirectory: () => folder, dev: 0, ino: 0, mode: folder ? 0o40755 : 0o100644, nlink: 1, uid: 0, gid: 0, rdev: 0,
    size: folder ? 0 : node.size, blksize: 4096, blocks: 0, atimeMs: 0, mtimeMs: 0, ctimeMs: 0,
  });
  const statOf = (path) => {
    path = tidy(path);
    if (folders.has(path)) return stat(null, true);
    if (!files.has(path)) throw failure('ENOENT');
    return stat(files.get(path), false);
  };
  const handle = (fd) => {
    if (!open.has(fd)) throw failure('EBADF');
    return open.get(fd);
  };
  const resize = (node, size) => {
    if (size > node.data.length) {
      const data = new Uint8Array(Math.max(size, Math.min(node.data.length * 2, node.data.length + (64 << 20)), 4096));
      data.set(node.data.subarray(0, node.size));
      node.data = data;
    } else if (size < node.size) {
      node.data.fill(0, size, node.size);
    }
    node.size = size;
  };
  const constants = { O_RDONLY: 0, O_WRONLY: 1, O_RDWR: 2, O_CREAT: 64, O_EXCL: 128, O_TRUNC: 512, O_APPEND: 1024, O_DIRECTORY: 65536 };
  let line = '';
  const text = new TextDecoder();

  globalThis.memory = {
    put(path, data) { files.set(tidy(path), { data, size: data.length }); },
    remove(path) { files.delete(tidy(path)); },
    drop(prefix, keep) { for (const path of files.keys()) if (path.startsWith(prefix) && !keep.has(path)) files.delete(path); },
  };
  globalThis.fs = {
    constants,
    writeSync(fd, data) { // the log of the program
      line += text.decode(data);
      const end = line.lastIndexOf('\n');
      if (end >= 0) { console.log(line.slice(0, end)); line = line.slice(end + 1); }
      return data.length;
    },
    write(fd, data, offset, length, position, done) {
      if (fd <= 2) { done(null, this.writeSync(fd, data.slice(offset, offset + length))); return; }
      answer(done, () => {
        const file = handle(fd);
        const at = file.append ? file.node.size : position ?? file.at;
        if (at + length > file.node.size) resize(file.node, at + length);
        file.node.data.set(data.subarray(offset, offset + length), at);
        file.node.changed = true;
        if (position === null) file.at = at + length;
        return length;
      });
    },
    read(fd, data, offset, length, position, done) {
      answer(done, () => {
        const file = handle(fd);
        const at = position ?? file.at;
        const part = file.node.data.subarray(at, Math.min(at + length, file.node.size));
        data.set(part, offset);
        if (position === null) file.at = at + part.length;
        return part.length;
      });
    },
    open(path, flags, mode, done) {
      answer(done, () => {
        path = tidy(path);
        let node = files.get(path);
        if (folders.has(path)) node = { data: new Uint8Array(0), size: 0, folder: true };
        else if (node && flags & constants.O_CREAT && flags & constants.O_EXCL) throw failure('EEXIST');
        else if (!node && !(flags & constants.O_CREAT)) throw failure('ENOENT');
        else if (!node) files.set(path, node = { data: new Uint8Array(0), size: 0, changed: true });
        else if (flags & constants.O_TRUNC) { resize(node, 0); node.changed = true; }
        open.set(++next, { path, node, at: 0, append: !!(flags & constants.O_APPEND) });
        return next;
      });
    },
    close(fd, done) {
      answer(done, () => {
        const { path, node } = handle(fd);
        open.delete(fd);
        if (node.changed && files.get(path) === node) saved(path, node);
      });
    },
    rename(from, to, done) {
      from = tidy(from);
      to = tidy(to);
      const node = files.get(from);
      if (!node) { done(failure('ENOENT')); return; }
      const before = files.get(to);
      files.delete(from);
      files.set(to, node);
      const stored = saved(to, node, from);
      if (!stored) { done(null); return; }
      stored.then((ok) => {
        if (ok) { done(null); return; }
        files.set(from, node);
        if (before) files.set(to, before);
        else files.delete(to);
        done(failure('EBUSY'));
      });
    },
    unlink(path, done) { answer(done, () => { if (!files.delete(tidy(path))) throw failure('ENOENT'); }); },
    rmdir(path, done) { answer(done, () => { if (!folders.delete(tidy(path))) throw failure('ENOENT'); }); },
    mkdir(path, mode, done) {
      answer(done, () => {
        if (folders.has(tidy(path))) throw failure('EEXIST');
        folders.add(tidy(path));
      });
    },
    readdir(path, done) { answer(done, () => [...files.keys()].filter((name) => name.slice(0, name.lastIndexOf('/')) === tidy(path)).map((name) => name.slice(name.lastIndexOf('/') + 1))); },
    stat(path, done) { answer(done, () => statOf(path)); },
    lstat(path, done) { answer(done, () => statOf(path)); },
    fstat(fd, done) { answer(done, () => { const { node } = handle(fd); return stat(node, !!node.folder); }); },
    truncate(path, size, done) { answer(done, () => { const node = files.get(tidy(path)); if (!node) throw failure('ENOENT'); resize(node, size); }); },
    ftruncate(fd, size, done) { answer(done, () => { resize(handle(fd).node, size); }); },
    fsync(fd, done) { done(null); },
    chmod(path, mode, done) { done(null); },
    fchmod(fd, mode, done) { done(null); },
    chown(path, uid, gid, done) { done(null); },
    fchown(fd, uid, gid, done) { done(null); },
    lchown(path, uid, gid, done) { done(null); },
    utimes(path, atime, mtime, done) { done(null); },
    readlink(path, done) { done(failure('EINVAL')); },
    link(from, to, done) { done(failure('ENOSYS')); },
    symlink(from, to, done) { done(failure('ENOSYS')); },
  };
})();
