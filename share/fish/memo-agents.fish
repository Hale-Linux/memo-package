# Where the makers' own installers put their agents.
for dir in ~/.local/bin ~/.opencode/bin
    if test -d $dir; and not contains -- $dir $PATH
        set -gx PATH $dir $PATH
    end
end
