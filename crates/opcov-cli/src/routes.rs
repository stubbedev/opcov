use std::fs;
use std::path::Path;

use opcov_php::{Index, Project, RouteTable, Routes};

use crate::failure::Failure;

pub(crate) fn table(
    path: Option<&Path>,
    project: &Project,
    index: &Index,
) -> Result<RouteTable, Failure> {
    let Some(path) = path else {
        return Ok(RouteTable::default());
    };
    let bytes = fs::read(path).map_err(|error| return Failure::io("read", path, &error))?;
    return Routes::parse(&bytes)
        .and_then(|routes| return RouteTable::new(&routes, project, index))
        .map_err(|error| {
            return Failure::failed(format!(
                "cannot read the routes {}: {error}",
                path.display()
            ));
        });
}
