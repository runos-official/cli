package cmd

// deployLocalFilesHelp is the part of runos deploy's help that says which
// local files a deploy writes.
const deployLocalFilesHelp = `
Local files:
  A deploy that is refused, or that fails before the server accepts it,
  changes none of your files. An accepted deploy writes the ids into
  runos.yaml and writes that file again from its values: comments and the
  order of its keys are not kept. It adds env vars that only the server
  has to your env files, and names them at the end. An env file that gets
  such a var is written again in sorted and quoted form: comments in them
  are not kept. runos.yaml or an env file that you change while the deploy
  runs is not written over. If runos.yaml then has no app id, the deploy
  prints the id and says where it belongs. A name that a requires entry
  injects is not added to the plain env file.
`
