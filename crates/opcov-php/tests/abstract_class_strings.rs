#[cfg(test)]
mod abstract_class_strings {
    use std::path::Path;
    use std::sync::OnceLock;

    use opcov_php::{Index, Project, Request};

    const MAILS: [&str; 7] = [
        "AcceptedMail",
        "CancelledMail",
        "DeclinedMail",
        "DefaultMail",
        "PdfMail",
        "ReminderMail",
        "UnrelatedMail",
    ];

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| {
            let root =
                Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/abstract_class_strings");
            return Index::build(&Project::open(&root).unwrap()).unwrap();
        });
    }

    fn constructed(within: &str) -> Vec<String> {
        let request = Request {
            targets: MAILS
                .iter()
                .map(|mail| {
                    return format!("method App\\Mail\\{mail}::__construct")
                        .parse()
                        .unwrap();
                })
                .collect(),
            within: vec![within.to_owned()],
        };
        return index()
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| {
                return format!(
                    "{}:{} {} {:?}",
                    found.path, found.line, found.target, found.resolution
                );
            })
            .collect();
    }

    #[test]
    fn an_abstract_method_returns_the_classes_of_every_concrete_descendants_implementation() {
        assert_eq!(
            constructed("app/Receipts/SendReceipt.php"),
            [
                "app/Receipts/SendReceipt.php:12 method App\\Mail\\AcceptedMail::__construct Typed",
                "app/Receipts/SendReceipt.php:12 method App\\Mail\\DeclinedMail::__construct Typed",
            ],
            "$this can be any concrete descendant, including one below an abstract class that implements nothing"
        );
    }

    #[test]
    fn an_interface_method_returns_the_classes_of_every_implementors_resolved_method() {
        assert_eq!(
            constructed("app/Notices/Sender.php"),
            [
                "app/Notices/Sender.php:10 method App\\Mail\\CancelledMail::__construct Typed",
                "app/Notices/Sender.php:10 method App\\Mail\\ReminderMail::__construct Typed",
            ],
            "an implementor through an extending interface, and one whose method comes from its parent's trait"
        );
    }

    #[test]
    fn an_overridden_concrete_method_returns_its_own_classes_and_every_overrides() {
        assert_eq!(
            constructed("app/Exports/Export.php"),
            [
                "app/Exports/Export.php:17 method App\\Mail\\DefaultMail::__construct Typed",
                "app/Exports/Export.php:17 method App\\Mail\\PdfMail::__construct Typed",
            ],
            "a descendant that inherits the method runs the base body, one that overrides it runs its own"
        );
    }

    #[test]
    fn an_abstract_method_with_one_implementation_not_returning_a_class_constant_stays_unresolved()
    {
        let expected: Vec<String> = MAILS
            .iter()
            .map(|mail| {
                return format!(
                    "app/Opaque/SendOpaque.php:12 method App\\Mail\\{mail}::__construct Unresolved(Receiver)"
                );
            })
            .collect();
        assert_eq!(constructed("app/Opaque/SendOpaque.php"), expected);
    }
}
