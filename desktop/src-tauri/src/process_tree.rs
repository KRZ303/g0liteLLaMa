use sysinfo::{Pid, Process, System};

/// Kills only processes that were descendants of the exact owned child in one
/// fresh process-table snapshot. Descendants are signalled deepest-first so a
/// wedged controller cannot leave its managed runtime tree behind.
pub fn kill_owned_process_tree(root: u32) -> usize {
    let system = System::new_all();
    let parents = system
        .processes()
        .iter()
        .map(|(pid, process)| (pid.as_u32(), process.parent().map(Pid::as_u32)))
        .collect::<Vec<_>>();
    let owned = owned_process_order(root, &parents);
    for pid in &owned {
        if let Some(process) = system.process(Pid::from_u32(*pid)) {
            let _ = Process::kill(process);
        }
    }
    owned.len()
}

fn owned_process_order(root: u32, parents: &[(u32, Option<u32>)]) -> Vec<u32> {
    if !parents.iter().any(|(pid, _)| *pid == root) {
        return Vec::new();
    }
    let mut depths = vec![(root, 0usize)];
    loop {
        let mut changed = false;
        for (pid, parent) in parents {
            if depths.iter().any(|(owned, _)| owned == pid) {
                continue;
            }
            if let Some((_, depth)) = depths.iter().find(|(owned, _)| Some(*owned) == *parent) {
                depths.push((*pid, depth + 1));
                changed = true;
            }
        }
        if !changed {
            break;
        }
    }
    depths.sort_unstable_by(|left, right| right.1.cmp(&left.1));
    depths.into_iter().map(|(pid, _)| pid).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn owned_tree_is_deepest_first_and_excludes_unrelated_processes() {
        let parents = [
            (10, None),
            (11, Some(10)),
            (12, Some(11)),
            (13, Some(10)),
            (20, None),
            (21, Some(20)),
        ];
        let order = owned_process_order(10, &parents);
        assert_eq!(order.first(), Some(&12));
        assert_eq!(order.last(), Some(&10));
        assert_eq!(order.len(), 4);
        assert!(!order.contains(&20));
        assert!(!order.contains(&21));
    }

    #[test]
    fn missing_root_never_targets_reparented_processes() {
        assert!(owned_process_order(10, &[(11, None), (12, Some(11))]).is_empty());
    }

    #[cfg(unix)]
    #[test]
    fn kills_spawned_descendants_without_touching_an_unrelated_process() {
        use std::{
            io::{BufRead, BufReader},
            process::{Child, Command, Stdio},
            thread,
            time::{Duration, Instant},
        };

        struct ChildGuard(Child);
        impl Drop for ChildGuard {
            fn drop(&mut self) {
                let _ = kill_owned_process_tree(self.0.id());
                let _ = self.0.kill();
                let _ = self.0.wait();
            }
        }

        let mut tree = Command::new("/bin/sh")
            .args(["-c", "sleep 60 & echo $!; wait"])
            .stdout(Stdio::piped())
            .spawn()
            .unwrap();
        let root = tree.id();
        let grandchild = BufReader::new(tree.stdout.take().unwrap())
            .lines()
            .next()
            .unwrap()
            .unwrap()
            .parse::<u32>()
            .unwrap();
        let mut tree = ChildGuard(tree);
        let mut unrelated = ChildGuard(Command::new("sleep").arg("60").spawn().unwrap());

        assert!(kill_owned_process_tree(root) >= 2);
        tree.0.wait().unwrap();
        let deadline = Instant::now() + Duration::from_secs(2);
        loop {
            let system = System::new_all();
            if system.process(Pid::from_u32(grandchild)).is_none() {
                break;
            }
            assert!(
                Instant::now() < deadline,
                "owned grandchild {grandchild} remained"
            );
            thread::sleep(Duration::from_millis(20));
        }
        assert!(unrelated.0.try_wait().unwrap().is_none());
    }
}
