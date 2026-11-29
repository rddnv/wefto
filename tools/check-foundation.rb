# frozen_string_literal: true

Encoding.default_external = Encoding::UTF_8
Encoding.default_internal = Encoding::UTF_8

# Read-only acceptance check for Wefto's own engineering foundation.
require "json"
require "psych"
require "pathname"
require "set"
require "time"

Dir.chdir(File.expand_path("..", __dir__))
ROOT = Pathname.pwd.realpath
ID = /\A[A-Za-z0-9_.-]{1,64}\z/
DIGEST = /\A[0-9a-f]{64}\z/

class UniqueKeys < Hash
  def []=(key, value)
    raise "Duplicate key #{key.inspect}" if key?(key)
    super
  end
end

def check(condition, message)
  raise message unless condition
end

def fields(object, *keys)
  check(object.is_a?(Hash) && (keys - object.keys).empty?, "Expected fields #{keys.join(', ')}")
end

def list(value)
  check(value.is_a?(Array), "Expected an array")
  value
end

def nonblank(value)
  value.is_a?(String) && !value.strip.empty?
end

def project_file(name)
  path = Pathname.new(name)
  check(!path.absolute? && !name.include?("\\") && !name.match?(/\A[A-Za-z]:/), "Invalid relative path #{name}")
  real = path.realpath
  check(real.to_s.start_with?(ROOT.to_s + "/") && real.file?, "Invalid project file #{name}")
  real
end

def headings(path)
  path.readlines.map do |line|
    heading = line[/^#+ (.+?)\s*$/, 1]
    heading.downcase.gsub(/[^\p{Alnum} _-]/, "").tr(" ", "-") if heading
  end.compact
end

def reference(ref, parent = Pathname.new("."))
  check(nonblank(ref), "Empty reference")
  name, fragment = ref.split("#", 2)
  check(!Pathname.new(name).absolute?, "Absolute reference #{ref}")
  target = project_file(parent.join(name).to_s)
  check(headings(target).include?(fragment), "Missing anchor #{ref}") if fragment
end

def json(path)
  JSON.parse(project_file(path).read, object_class: UniqueKeys)
end

def unique_ids(records)
  ids = list(records).map { |r| r.fetch("id") }
  check(ids.all? { |id| ID.match?(id) } && ids.uniq == ids, "Invalid or duplicate IDs")
  ids
end

def plain_yaml(node)
  check(!node.is_a?(Psych::Nodes::Alias), "YAML alias")
  check(!node.respond_to?(:anchor) || !node.anchor, "YAML anchor")
  check(!node.respond_to?(:tag) || !node.tag, "YAML tag")
  if node.is_a?(Psych::Nodes::Mapping)
    keys = node.children.each_slice(2).map { |key, _| key.value }
    check(keys.uniq == keys && !keys.include?("<<"), "Duplicate or merged YAML key")
  end
  Array(node.children).each { |child| plain_yaml(child) }
end

config_text = project_file(".wefto/config.yaml").read
stream = Psych.parse_stream(config_text)
check(stream.children.size == 1, "Expected one YAML document")
plain_yaml(stream)
config = Psych.safe_load(config_text)
fields(config, "schema_version", "context_budget_bytes", "stack_overrides", "checks", "integrations")
check(config["context_budget_bytes"].is_a?(Integer) && config["context_budget_bytes"].positive?, "Budget")
overrides = config.fetch("stack_overrides")
check(overrides.is_a?(Hash) && (overrides.keys - %w[languages frameworks packages tests conventions]).empty?, "Stack categories")
overrides.each_value { |v| check(list(v).all? { |s| nonblank(s) }, "Stack value") }
unique_ids(config["checks"])
config["checks"].each do |record|
  fields(record, "argv", "cwd", "timeout_seconds")
  check(list(record["argv"]).any? && record["argv"].all? { |s| s.is_a?(String) } && nonblank(record["argv"][0]), "Check argv")
  cwd = Pathname.new(record["cwd"])
  check(!cwd.absolute? && !cwd.each_filename.include?(".."), "Check directory")
  check(record["timeout_seconds"].is_a?(Integer) && record["timeout_seconds"].positive?, "Check timeout")
end
check(list(config["integrations"]).all? { |id| ID.match?(id) }, "Integration ID")

state = json(".wefto/state.json")
manifest = json(".wefto/manifest.json")
[config, state, manifest].each { |r| check(r["schema_version"].eql?(1), "Expected v1") }
fields(manifest, "formats", "files", "migration")
check(manifest["formats"] == { "config" => 1, "state" => 1, "memory" => 1 }, "Format versions")
check(manifest["migration"].nil?, "Foundation checkout has pending migration")
baseline = %w[AGENTS.md README.md .wefto/config.yaml .wefto/state.json .wefto/memory.md .wefto/manifest.json]
check((baseline - manifest.fetch("files").keys).empty?, "Missing baseline ownership")
manifest["files"].each do |path, record|
  project_file(path)
  check(%w[managed project].include?(record["ownership"]), "Ownership of #{path}")
  check(DIGEST.match?(record.fetch("baseline_sha256")), "Baseline of #{path}") if record["ownership"] == "managed"
end

roadmap = project_file("docs/roadmap.md").read
parts = roadmap.split(/^## Batch (\d\d)\s*$/).drop(1)
batches = parts.each_slice(2).to_h
check(parts.size == 2 * batches.size && batches.size >= 16 && batches.keys == (0...batches.size).map { |n| "%02d" % n }, "Batch IDs/order")
steps = {}
batches.each do |id, body|
  %w[Dependencies Required\ context Scope,\ deliverables\ and\ non-goals Interface\ contracts Edge\ cases\ and\ security Required\ tests Acceptance\ and\ Definition\ of\ Done Checkpoint\ and\ handoff Recommended\ capability\ and\ reasoning\ effort].each do |field|
    check(body.include?("**#{field}** — "), "Batch #{id} missing #{field}")
  end
  deps = body[/\*\*Dependencies\*\* — (.+)\./, 1]
  check(deps == "None" ? id == "00" : deps.split(", ").all? { |d| batches.key?(d) && d < id }, "Dependencies for #{id}")
  steps[id] = body.scan(/^- \x60(\d\d\.[a-z])\x60 /).flatten
  expected = ("a".."z").first(steps[id].size).map { |suffix| "#{id}.#{suffix}" }
  check(steps[id].size >= 2 && steps[id] == expected, "Subtasks for #{id}")
end

product = project_file("docs/product.md").read
requirements = product.scan(/^\| (R\d\d) \|/).flatten
check(requirements == (1..14).map { |n| "R%02d" % n }, "Requirement IDs")
check(product.scan(/^(\d+)\. \*\*/).flatten.map(&:to_i) == (1..20).to_a, "Constitution")
fields(state, "revision", "tasks", "active_task", "checkpoint", "next_batch")
check(state["revision"].is_a?(Integer) && state["revision"].positive?, "Revision")
ids = unique_ids(state["tasks"])
check(state["active_task"].nil? || ids.include?(state["active_task"]), "Active task")
check(state["next_batch"].nil? || batches.key?(state["next_batch"]), "Next batch")
if !state["checkpoint"].nil?
  cp = state["checkpoint"]
  fields(cp, "task_id", "state_revision", "captured_at", "git", "inventory", "limitations")
  check(ids.include?(cp["task_id"]), "Checkpoint task")
  check(cp["state_revision"].is_a?(Integer) && cp["state_revision"].positive? && cp["state_revision"] <= state["revision"], "Checkpoint revision")
  Time.iso8601(cp["captured_at"])
  if !cp["git"].nil?
    fields(cp["git"], "head", "branch")
  end
  seen_cp_paths = {}
  list(cp["inventory"]).each do |entry|
    fields(entry, "path", "index_status", "worktree_status", "index_oid", "sha256")
    path_str = entry["path"]
    check(nonblank(path_str) && !seen_cp_paths[path_str], "Checkpoint inventory path")
    seen_cp_paths[path_str] = true
    check(entry["sha256"].nil? || DIGEST.match?(entry["sha256"]), "Checkpoint inventory digest")
  end
  list(cp["limitations"]).each { |lim| check(nonblank(lim), "Checkpoint limitation") }
end
state["tasks"].each do |task|
  fields(task, *%w[id batch objective acceptance status completed next_action blockers references evidence])
  batch = task["batch"]
  check(batch.nil? || batches.key?(batch), "Task batch")
  check(nonblank(task["objective"]) && nonblank(task["next_action"]), "Task objective/next action")
  reference(task["acceptance"])
  check(task["acceptance_sha256"].nil? || DIGEST.match?(task["acceptance_sha256"]), "Task acceptance digest")
  list(task["references"]).each { |ref| reference(ref) }
  completed = list(task["completed"])
  check(completed == completed.uniq && completed.all? { |step| ID.match?(step) }, "Completed steps")
  check((completed - steps.fetch(batch)).empty?, "Unknown subtask") if batch
  status = task["status"]
  blockers = list(task["blockers"])
  check(%w[in_progress blocked complete].include?(status) && blockers.all? { |s| nonblank(s) }, "Task status/blockers")
  check(status != "blocked" || !blockers.empty?, "Missing blocker")
  check(status != "complete" || (blockers.empty? && !task["evidence"].empty?), "Incomplete task evidence")
  unique_ids(task["evidence"])
  task["evidence"].each do |e|
    fields(e, *%w[command outcome tested_at inputs summary])
    Time.iso8601(e["tested_at"])
    check(nonblank(e["command"]) && nonblank(e["summary"]), "Evidence description")
    check(%w[passed failed unavailable skipped timed_out].include?(e["outcome"]), "Evidence outcome")
    inputs = list(e["inputs"])
    check(e["outcome"] != "passed" || !inputs.empty?, "Unattributed pass")
    check(e["input_set_sha256"].nil? || DIGEST.match?(e["input_set_sha256"]), "Evidence input set digest")
    check(e["index_sha256"].nil? || DIGEST.match?(e["index_sha256"]), "Evidence index digest")
    inputs.each do |input|
      project_file(input.fetch("path"))
      check(DIGEST.match?(input.fetch("sha256")), "Evidence input digest")
    end
  end
end

links = 0
Dir.glob("{AGENTS.md,README.md,.wefto/memory.md,docs/**/*.md}").each do |name|
  source = project_file(name)
  source.read.scan(/\[[^\]]+\]\(([^)\s]+)\)/).flatten.each do |ref|
    next if ref.match?(%r{\Ahttps?://})
    reference(ref, Pathname.new(File.dirname(name)))
    links += 1
  end
end
puts "Validated 3 structured files, #{requirements.size} requirement IDs, 20 principles, #{batches.size} batch specifications and #{links} local links."
